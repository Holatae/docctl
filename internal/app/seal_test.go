package app

import (
	"archive/zip"
	"github.com/Holatae/docctl/internal/assets"
	"github.com/Holatae/docctl/pkg/seal"
	"os"
	"os/exec"
	"path/filepath"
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

// doSeal förseglar med en upplåst testnyckel och inställningarna i
// arbetsutrymmet.
func doSeal(kallorDir string, entity *openpgp.Entity, force bool) error {
	return DoSeal(kallorDir, seal.NewEntitySigner(entity), SealOptions{Force: force})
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

	if err := doSeal(källorDir, entity, false); err != nil {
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

	if err := doSeal(pathToSources, entity, false); err != nil {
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

	if err := doSeal(kallorDir, entity, false); err != nil {
		t.Fatalf("DoSeal misslyckades: %v", err)
	}
	if _, err := os.Stat(filepath.Join(other, ".tooling")); !os.IsNotExist(err) {
		t.Error("DoSeal skapade .tooling i arbetskatalogen")
	}
	if !strings.Contains(readManifest(t, arkivDir), "rapport.pdf") {
		t.Error("Manifestet saknar rapport.pdf")
	}
}

func TestResealRemovesStaleOts(t *testing.T) {
	entity := loadTestEntity(t)
	root := t.TempDir()
	makeWorkspace(t, root, Settings{CreateZIP: true})
	kallorDir, arkivDir := makeArchive(t, root, map[string]string{"a.pdf": "a"})

	if err := doSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	// Simulera en tidsstämpel från förra förseglingen
	otsPath := filepath.Join(arkivDir, "ATTESTATION.md.sig.ots")
	if err := os.WriteFile(otsPath, []byte("gammal"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := doSeal(kallorDir, entity, false); err == nil {
		t.Fatal("Omförsegling utan --force borde nekas")
	}
	if err := doSeal(kallorDir, entity, true); err != nil {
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

func boolPtr(b bool) *bool { return &b }

// TestSealFlagsOverrideConfig kontrollerar att --zip och --ots går före
// inställningarna i config.yaml.
func TestSealFlagsOverrideConfig(t *testing.T) {
	entity := loadTestEntity(t)
	root := t.TempDir()
	makeWorkspace(t, root, Settings{CreateZIP: true})
	kallorDir, _ := makeArchive(t, root, map[string]string{"a.pdf": "a"})
	zipPath := filepath.Join(root, "möte", "möte_Arkivpaket.zip")

	if err := DoSeal(kallorDir, seal.NewEntitySigner(entity), SealOptions{ZIP: boolPtr(false)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(zipPath); !os.IsNotExist(err) {
		t.Error("ZIP skapades trots ZIP=false")
	}

	makeWorkspace(t, root, Settings{CreateZIP: false})
	if err := DoSeal(kallorDir, seal.NewEntitySigner(entity), SealOptions{Force: true, ZIP: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(zipPath); err != nil {
		t.Errorf("ZIP skapades inte trots ZIP=true: %v", err)
	}
}

// TestDoSealDir förseglar en mapp som inte följer docctl-strukturen.
func TestDoSealDir(t *testing.T) {
	entity := loadTestEntity(t)
	root := t.TempDir()
	dir := filepath.Join(root, "leverans")
	if err := os.MkdirAll(filepath.Join(dir, "underlag"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"rapport.pdf", "underlag/data.csv"} {
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(t.TempDir())

	if err := DoSealDir(dir, seal.NewEntitySigner(entity), SealOptions{ZIP: boolPtr(true)}); err != nil {
		t.Fatalf("DoSealDir misslyckades: %v", err)
	}
	m := readManifest(t, dir)
	for _, want := range []string{"  rapport.pdf\n", "  underlag/data.csv\n"} {
		if !strings.Contains(m, want) {
			t.Errorf("Manifestet saknar %s", want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "leverans_Arkivpaket.zip")); err != nil {
		t.Errorf("ZIP-arkivet skapades inte bredvid mappen: %v", err)
	}
	if _, err := os.Stat(".tooling"); !os.IsNotExist(err) {
		t.Error("DoSealDir skapade .tooling i arbetskatalogen")
	}
}

func TestDoSealDirNamesZIPAfterParentOfArkiv(t *testing.T) {
	entity := loadTestEntity(t)
	root := t.TempDir()
	_, arkivDir := makeArchive(t, root, map[string]string{"a.pdf": "a"})
	if err := DoSealDir(arkivDir, seal.NewEntitySigner(entity), SealOptions{ZIP: boolPtr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "möte", "möte_Arkivpaket.zip")); err != nil {
		t.Errorf("ZIP-arkivet döptes inte efter mötesmappen: %v", err)
	}
}

func TestDoSealDirRejectsFile(t *testing.T) {
	entity := loadTestEntity(t)
	f := filepath.Join(t.TempDir(), "fil.pdf")
	if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := DoSealDir(f, seal.NewEntitySigner(entity), SealOptions{}); err == nil {
		t.Fatal("DoSealDir accepterade en fil")
	}
}

// TestSealWritesOrganizationMetadata kontrollerar att föreningens namn,
// organisationsnummer och docctl-versionen hamnar i manifestet.
func TestSealWritesOrganizationMetadata(t *testing.T) {
	entity := loadTestEntity(t)
	cwd, id := setupTestOrg(t)
	kallorDir, arkivDir := makeArchive(t, filepath.Join(cwd, id, "Årsakter", "2025", "styrelsen"), map[string]string{"a.pdf": "a"})
	if err := doSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	m, err := seal.ParseManifest([]byte(readManifest(t, arkivDir)))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"organization-id":     id,
		"organization":        "Test Organization",
		"organization-number": "111111-1111",
		"generator":           "docctl " + Version(),
	}
	for k, v := range want {
		if m.Metadata[k] != v {
			t.Errorf("%s = %q, förväntade %q", k, m.Metadata[k], v)
		}
	}
	if m.SignerFingerprint != seal.NewEntitySigner(entity).Fingerprint() {
		t.Errorf("signer-fingerprint = %q", m.SignerFingerprint)
	}
}

func TestSealOutsideOrganizationHasNoOrgMetadata(t *testing.T) {
	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), map[string]string{"a.pdf": "a"})
	if err := doSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	m, err := seal.ParseManifest([]byte(readManifest(t, arkivDir)))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Metadata["organization"]; ok {
		t.Error("Manifestet har en förening trots att arkivet ligger utanför ett arbetsutrymme")
	}
}

func TestVersion(t *testing.T) {
	if Version() == "" {
		t.Fatal("Version() är tom")
	}
	old := version
	t.Cleanup(func() { version = old })
	version = "v9.9.9"
	if Version() != "v9.9.9" {
		t.Errorf("Version() = %q, förväntade värdet från -ldflags", Version())
	}
}
