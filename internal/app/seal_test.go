package app

import (
	"archive/zip"
	"docctl/internal/assets"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
)

const testPrivateKey = `-----BEGIN PGP PRIVATE KEY BLOCK-----

xVgEafTjLBYJKwYBBAHaRw8BAQdARpBJWVuRtM4bx7QAus5Z+QUyqFgRYgIA
iRCvleqK0DAAAP4kGdupuqCV4W6qH0L7kCD/LGveS+j6BZy0sg588NYk5RK0
zRV0ZXN0IDx0ZXN0QHRlc3QudGVzdD7CwBMEExYKAIUFgmn04ywDCwkHCRCh
W+Mt6yxRoEUUAAAAAAAcACBzYWx0QG5vdGF0aW9ucy5vcGVucGdwanMub3Jn
YpFL/5s4ci5aftzha2Rs1xc33Fe1Z9LcdBkurufjv5EFFQoIDgwEFgACAQIZ
AQKbAwIeARYhBLRbZ4GAGCGKxaaJ6qFb4y3rLFGgAAAiYAEAiB0PjFvN4e5i
FL4NRx9/ZWjdq9f0DmF4KPXDcn6r/wAA/jEpAaWuRRKRx1hlHFj3CrUHHG3W
22BcXdxtBrsgHN4Cx10EafTjLBIKKwYBBAGXVQEFAQEHQBS4iVhi4PWxWo+q
6S/l2mjQ6KCqIEhzBSNxSaQdazkiAwEIBwAA/30zovYSRJnF7kx2NVfT/CUn
vvHO/FAeS2uJ7mouJJpAEPzCvgQYFgoAcAWCafTjLAkQoVvjLessUaBFFAAA
AAAAHAAgc2FsdEBub3RhdGlvbnMub3BlbnBncGpzLm9yZ5rSuCup8xzc2UBI
4ReltyE4gTOXJMSLozoYtfTtSSs5ApsMFiEEtFtngYAYIYrFponqoVvjLess
UaAAAAp0AQCYDGghx6dQdPqMDL7l4BHAjChNXAY99mlRYiHQirzJpgD+P6Jb
M4JF1ODBz4lP2o38ZyS9wYC9N/sL/Y+Ihzhy9A0=
=duWz
-----END PGP PRIVATE KEY BLOCK-----`

func loadTestEntity(t *testing.T) *openpgp.Entity {
	t.Helper()
	entities, err := openpgp.ReadArmoredKeyRing(strings.NewReader(testPrivateKey))
	if err != nil || len(entities) == 0 {
		t.Fatalf("Failed to load test PGP entity: %v", err)
	}
	return entities[0]
}

func TestSealFODT(t *testing.T) {
	if _, err := exec.LookPath("libreoffice"); err != nil {
		t.Skip("libreoffice saknas på PATH — hoppar över FODT-seal-test")
	}

	entity := loadTestEntity(t)
	cwd, id := setupTestOrg(t)

	källorDir := filepath.Join(cwd, id, "Årsakter", "2025", "styrelsen", "2025-05-05", "källor")
	arkivDir := filepath.Join(cwd, id, "Årsakter", "2025", "styrelsen", "2025-05-05", "arkiv")

	_ = CreateFODTDocument(källorDir, "protokoll", "__blank__", assets.Files)
	_ = DoBuild(källorDir, false)

	if err := DoSeal(källorDir, entity, false); err != nil {
		t.Fatalf("DoSeal misslyckades: %v", err)
	}

	if _, err := os.Stat(filepath.Join(arkivDir, "ATTESTATION.md.sig")); os.IsNotExist(err) {
		t.Fatal("ATTESTATION.md.sig saknas efter seal")
	}

	data, err := os.ReadFile(filepath.Join(arkivDir, "ATTESTATION.md"))
	if err != nil {
		t.Fatalf("Kunde inte läsa ATTESTATION.md: %v", err)
	}
	if !strings.Contains(string(data), "protokoll.fodt") {
		t.Error("ATTESTATION.md saknar hash för protokoll.fodt")
	}
}

func TestSeal(t *testing.T) {
	entity := loadTestEntity(t)

	cwd, id := setupTestOrg(t)

	parentDir := filepath.Join(cwd, id, "Årsakter", "2025", "styrelsen", "2025-05-05")
	pathToSources := filepath.Join(parentDir, "källor")
	archiveDir := filepath.Join(parentDir, "arkiv")

	_ = CreateProtokoll(cwd, id, "styrelsen", "2025-05-05")

	_ = DoBuild(pathToSources, false)

	if err := DoSeal(pathToSources, entity, false); err != nil {
		t.Fatalf("Failed to seal: %s", err)
	}

	if _, err := os.Stat(filepath.Join(archiveDir, "ATTESTATION.md.sig")); os.IsNotExist(err) {
		t.Fatalf("Failed to find ATTESTATION FILE: %s", err)
	}
}

// makeArchive skapar {root}/möte/källor och {root}/möte/arkiv med files
// (relativ sökväg → innehåll). Returnerar källor- och arkiv-mappen.
func makeArchive(t *testing.T, root string, files map[string]string) (string, string) {
	t.Helper()
	kallorDir := filepath.Join(root, "möte", "källor")
	arkivDir := filepath.Join(root, "möte", "arkiv")
	if err := os.MkdirAll(kallorDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		p := filepath.Join(arkivDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return kallorDir, arkivDir
}

// makeWorkspace skapar .tooling/config.yaml i root med givna inställningar.
func makeWorkspace(t *testing.T, root string, settings Settings) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Settings = settings
	if err := SaveConfig(root, cfg); err != nil {
		t.Fatal(err)
	}
}

func readManifest(t *testing.T, arkivDir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(arkivDir, "ATTESTATION.md"))
	if err != nil {
		t.Fatalf("Kunde inte läsa ATTESTATION.md: %v", err)
	}
	return string(data)
}

func TestSealOutsideWorkspaceDoesNotCreateConfig(t *testing.T) {
	entity := loadTestEntity(t)
	root := t.TempDir()
	kallorDir, arkivDir := makeArchive(t, filepath.Join(root, "projekt"), map[string]string{"rapport.pdf": "pdf"})

	other := filepath.Join(root, "annan-mapp")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(other)

	if err := DoSeal(kallorDir, entity, false); err != nil {
		t.Fatalf("DoSeal misslyckades: %v", err)
	}
	if _, err := os.Stat(filepath.Join(other, ".tooling")); !os.IsNotExist(err) {
		t.Error("DoSeal skapade .tooling i arbetskatalogen")
	}
	if !strings.Contains(readManifest(t, arkivDir), "rapport.pdf") {
		t.Error("Manifestet saknar rapport.pdf")
	}
}

func TestSealAttestationText(t *testing.T) {
	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), map[string]string{"a.pdf": "a"})
	if err := DoSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, arkivDir)
	if !strings.Contains(m, "utgör det formellt justerade") {
		t.Errorf("Manifestet saknar korrekt intygandetext:\n%s", m)
	}
	if strings.Contains(m, "uthör") {
		t.Error("Manifestet innehåller stavfelet 'uthör'")
	}
}

func TestSealIncludesNestedAttestationNames(t *testing.T) {
	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), map[string]string{
		"protokoll.pdf":                    "pdf",
		"bilagor/ATTESTATION.md":           "bilaga",
		"bilagor/ATTESTATION.md.sig":       "bilaga",
		"bilagor/ATTESTATION.md.sig.ots":   "bilaga",
		"bilagor/.DS_Store":                "skräp",
		"bilagor/underlag/budget-2025.pdf": "budget",
	})
	if err := DoSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, arkivDir)
	for _, want := range []string{
		"`bilagor/ATTESTATION.md`",
		"`bilagor/ATTESTATION.md.sig`",
		"`bilagor/ATTESTATION.md.sig.ots`",
		"`bilagor/underlag/budget-2025.pdf`",
		"`protokoll.pdf`",
		"`PUBLIC_KEY.asc`",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("Manifestet saknar %s", want)
		}
	}
	if strings.Contains(m, ".DS_Store") {
		t.Error("Manifestet innehåller .DS_Store")
	}
	if strings.Contains(m, "- `ATTESTATION.md") {
		t.Error("Manifestet innehåller förseglingsfiler från arkivroten")
	}
}

func TestSealFailsOnUnreadableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root kan läsa alla mappar")
	}
	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), map[string]string{
		"a.pdf":                   "a",
		"bilagor/låst/hemlig.pdf": "hemlig",
	})
	locked := filepath.Join(arkivDir, "bilagor", "låst")
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	if err := DoSeal(kallorDir, entity, false); err == nil {
		t.Fatal("DoSeal lyckades trots att en mapp inte kunde läsas")
	}
	if _, err := os.Stat(filepath.Join(arkivDir, "ATTESTATION.md.sig")); !os.IsNotExist(err) {
		t.Error("Signatur skapades trots att förseglingen misslyckades")
	}
}

func TestSealRejectsSymlink(t *testing.T) {
	entity := loadTestEntity(t)
	root := t.TempDir()
	kallorDir, arkivDir := makeArchive(t, root, map[string]string{"a.pdf": "a"})
	outside := filepath.Join(root, "utanför.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(arkivDir, "länk.txt")); err != nil {
		t.Skipf("symlänkar stöds inte: %v", err)
	}
	if err := DoSeal(kallorDir, entity, false); err == nil {
		t.Fatal("DoSeal accepterade en symbolisk länk i arkivet")
	}
}

func TestResealRemovesStaleOts(t *testing.T) {
	entity := loadTestEntity(t)
	root := t.TempDir()
	makeWorkspace(t, root, Settings{CreateZIP: true})
	kallorDir, arkivDir := makeArchive(t, root, map[string]string{"a.pdf": "a"})

	if err := DoSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	// Simulera en tidsstämpel från förra förseglingen
	otsPath := filepath.Join(arkivDir, "ATTESTATION.md.sig.ots")
	if err := os.WriteFile(otsPath, []byte("gammal"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := DoSeal(kallorDir, entity, false); err == nil {
		t.Fatal("Omförsegling utan --force borde nekas")
	}
	if err := DoSeal(kallorDir, entity, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(otsPath); !os.IsNotExist(err) {
		t.Error("Gammal .ots-fil ligger kvar efter omförsegling")
	}
	if strings.Contains(readManifest(t, arkivDir), ".ots") {
		t.Error("Manifestet innehåller en gammal .ots-fil")
	}

	zr, err := zip.OpenReader(filepath.Join(root, "möte", "möte_Arkivpaket.zip"))
	if err != nil {
		t.Fatalf("Kunde inte öppna ZIP: %v", err)
	}
	defer func() { _ = zr.Close() }()
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, ".ots") {
			t.Error("ZIP innehåller en gammal .ots-fil")
		}
	}
}

// TestSealSignatureVerifies kontrollerar hela kedjan: signaturen ska vara
// giltig för manifestet och varje hash i manifestet ska stämma med filen.
func TestSealSignatureVerifies(t *testing.T) {
	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), map[string]string{
		"protokoll.pdf":     "pdf-innehåll",
		"bilagor/bilaga.md": "bilaga",
	})
	if err := DoSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}

	pub, err := os.Open(filepath.Join(arkivDir, "PUBLIC_KEY.asc"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pub.Close() }()
	keyring, err := openpgp.ReadArmoredKeyRing(pub)
	if err != nil {
		t.Fatalf("Kunde inte läsa PUBLIC_KEY.asc: %v", err)
	}

	manifest, err := os.Open(filepath.Join(arkivDir, "ATTESTATION.md"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = manifest.Close() }()
	sig, err := os.Open(filepath.Join(arkivDir, "ATTESTATION.md.sig"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sig.Close() }()

	if _, err := openpgp.CheckArmoredDetachedSignature(keyring, manifest, sig, nil); err != nil {
		t.Fatalf("Signaturen kunde inte verifieras: %v", err)
	}

	re := regexp.MustCompile("- `([^`]+)` \\(SHA-256: `([0-9a-f]{64})`\\)")
	matches := re.FindAllStringSubmatch(readManifest(t, arkivDir), -1)
	if len(matches) != 3 {
		t.Fatalf("Förväntade 3 filer i manifestet, fick %d", len(matches))
	}
	for _, m := range matches {
		got, err := HashFile(filepath.Join(arkivDir, filepath.FromSlash(m[1])))
		if err != nil {
			t.Fatal(err)
		}
		if got != m[2] {
			t.Errorf("Hash för %s stämmer inte: manifest %s, fil %s", m[1], m[2], got)
		}
	}
}

func TestSealRejectsEmptyArchive(t *testing.T) {
	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), map[string]string{".DS_Store": "skräp"})

	if err := DoSeal(kallorDir, entity, false); err == nil {
		t.Fatal("DoSeal förseglade ett arkiv utan innehållsfiler")
	}
	for _, name := range []string{"ATTESTATION.md", "ATTESTATION.md.sig", "PUBLIC_KEY.asc"} {
		if _, err := os.Stat(filepath.Join(arkivDir, name)); !os.IsNotExist(err) {
			t.Errorf("%s skapades trots att arkivet var tomt", name)
		}
	}
}

// TestSealFailureKeepsPreviousSeal simulerar ett signeringsfel vid
// omförsegling och kontrollerar att den tidigare förseglingen finns kvar
// oförändrad och att inga temporära filer lämnas kvar.
func TestSealFailureKeepsPreviousSeal(t *testing.T) {
	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), map[string]string{"a.pdf": "a"})
	if err := DoSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(arkivDir, otsName), []byte("tidsstämpel"), 0o644); err != nil {
		t.Fatal(err)
	}

	sealFiles := []string{manifestName, sigName, otsName, pubKeyName}
	before := map[string][]byte{}
	for _, name := range sealFiles {
		data, err := os.ReadFile(filepath.Join(arkivDir, name))
		if err != nil {
			t.Fatal(err)
		}
		before[name] = data
	}

	// Ny fil gör att ett nytt manifest skulle skilja sig från det gamla.
	if err := os.WriteFile(filepath.Join(arkivDir, "b.pdf"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}

	// En krypterad privatnyckel gör att signeringen misslyckas.
	locked := loadTestEntity(t)
	if err := locked.EncryptPrivateKeys([]byte("pin"), nil); err != nil {
		t.Fatal(err)
	}
	if err := DoSeal(kallorDir, locked, true); err == nil {
		t.Fatal("DoSeal lyckades trots att signeringen borde misslyckas")
	}

	for _, name := range sealFiles {
		data, err := os.ReadFile(filepath.Join(arkivDir, name))
		if err != nil {
			t.Fatalf("%s försvann efter misslyckad omförsegling: %v", name, err)
		}
		if string(data) != string(before[name]) {
			t.Errorf("%s ändrades trots att omförseglingen misslyckades", name)
		}
	}

	entries, err := os.ReadDir(arkivDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), sealTempPrefix) {
			t.Errorf("temporär fil lämnades kvar: %s", e.Name())
		}
	}
}

func TestSealIgnoresLeftoverTempFiles(t *testing.T) {
	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), map[string]string{
		"a.pdf":                 "a",
		sealTempPrefix + "1234": "rester från avbruten försegling",
	})
	if err := DoSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readManifest(t, arkivDir), sealTempPrefix) {
		t.Error("Manifestet innehåller en temporär förseglingsfil")
	}
}
