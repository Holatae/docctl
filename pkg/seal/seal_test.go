package seal

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
)

// makeDir skapar en mapp med files (relativ sökväg → innehåll).
func makeDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "arkiv")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func testSigner(t *testing.T) Signer {
	t.Helper()
	return NewEntitySigner(loadTestEntity(t))
}

func readManifest(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		t.Fatalf("Kunde inte läsa %s: %v", ManifestName, err)
	}
	return string(data)
}

var manifestLine = regexp.MustCompile("- `([^`]+)` \\(SHA-256: `([0-9a-f]{64})`\\)")

func TestSealAttestationText(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	if _, err := Seal(dir, testSigner(t), Options{}); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, dir)
	if !strings.Contains(m, "utgör det formellt justerade") {
		t.Errorf("Manifestet saknar korrekt intygandetext:\n%s", m)
	}
	if strings.Contains(m, "uthör") {
		t.Error("Manifestet innehåller stavfelet 'uthör'")
	}
}

func TestSealCustomTexts(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	if _, err := Seal(dir, testSigner(t), Options{Texts: &EnglishTexts}); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, dir)
	if !strings.Contains(m, "# Archive manifest") || !strings.Contains(m, "formally approved") {
		t.Errorf("Manifestet använder inte de angivna texterna:\n%s", m)
	}
	if strings.Contains(m, "Arkivmanifest") {
		t.Errorf("Manifestet innehåller svenska texter:\n%s", m)
	}
}

func TestSealResult(t *testing.T) {
	dir := makeDir(t, map[string]string{"b.pdf": "b", "a/c.pdf": "c"})
	when := time.Date(2026, 12, 1, 14, 3, 0, 0, time.UTC)
	signer := testSigner(t)
	res, err := Seal(dir, signer, Options{Now: func() time.Time { return when }})
	if err != nil {
		t.Fatal(err)
	}
	if !res.SealedAt.Equal(when) {
		t.Errorf("SealedAt = %v, förväntade %v", res.SealedAt, when)
	}
	if res.Fingerprint != signer.Fingerprint() || len(res.Fingerprint) != 40 {
		t.Errorf("Fingerprint = %q", res.Fingerprint)
	}
	var paths []string
	for _, f := range res.Files {
		paths = append(paths, f.Path)
	}
	want := []string{PublicKeyName, "a/c.pdf", "b.pdf"}
	if !slices.Equal(paths, want) {
		t.Errorf("Files = %v, förväntade %v", paths, want)
	}
	if res.ZIPPath != "" || res.Timestamped {
		t.Error("Varken ZIP eller tidsstämpel begärdes")
	}
}

func TestSealIncludesNestedSealNames(t *testing.T) {
	dir := makeDir(t, map[string]string{
		"protokoll.pdf":                    "pdf",
		"bilagor/ATTESTATION.md":           "bilaga",
		"bilagor/ATTESTATION.md.sig":       "bilaga",
		"bilagor/ATTESTATION.md.sig.ots":   "bilaga",
		"bilagor/.DS_Store":                "skräp",
		"bilagor/underlag/budget-2025.pdf": "budget",
	})
	if _, err := Seal(dir, testSigner(t), Options{}); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, dir)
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

func TestSealExclude(t *testing.T) {
	dir := makeDir(t, map[string]string{
		"a.pdf":          "a",
		"utkast/b.pdf":   "b",
		"anteckning.tmp": "tmp",
	})
	exclude := func(rel string) bool {
		return rel == "utkast" || strings.HasSuffix(rel, ".tmp")
	}
	if _, err := Seal(dir, testSigner(t), Options{Exclude: exclude}); err != nil {
		t.Fatal(err)
	}
	m := readManifest(t, dir)
	if strings.Contains(m, "utkast") || strings.Contains(m, ".tmp") {
		t.Errorf("Manifestet innehåller uteslutna filer:\n%s", m)
	}
	if !strings.Contains(m, "`a.pdf`") {
		t.Error("Manifestet saknar a.pdf")
	}
}

func TestSealFailsOnUnreadableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root kan läsa alla mappar")
	}
	dir := makeDir(t, map[string]string{
		"a.pdf":                   "a",
		"bilagor/låst/hemlig.pdf": "hemlig",
	})
	locked := filepath.Join(dir, "bilagor", "låst")
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	if _, err := Seal(dir, testSigner(t), Options{}); err == nil {
		t.Fatal("Seal lyckades trots att en mapp inte kunde läsas")
	}
	if _, err := os.Stat(filepath.Join(dir, SignatureName)); !os.IsNotExist(err) {
		t.Error("Signatur skapades trots att förseglingen misslyckades")
	}
}

func TestSealRejectsSymlink(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	outside := filepath.Join(t.TempDir(), "utanför.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "länk.txt")); err != nil {
		t.Skipf("symlänkar stöds inte: %v", err)
	}
	if _, err := Seal(dir, testSigner(t), Options{}); err == nil {
		t.Fatal("Seal accepterade en symbolisk länk i arkivet")
	}
}

func TestSealRejectsEmptyArchive(t *testing.T) {
	dir := makeDir(t, map[string]string{".DS_Store": "skräp"})
	if _, err := Seal(dir, testSigner(t), Options{}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("Seal gav %v, förväntade ErrEmpty", err)
	}
	for _, name := range []string{ManifestName, SignatureName, PublicKeyName} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s skapades trots att arkivet var tomt", name)
		}
	}
}

func TestSealRequiresForceToReseal(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	signer := testSigner(t)
	if _, err := Seal(dir, signer, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := Seal(dir, signer, Options{}); !errors.Is(err, ErrAlreadySealed) {
		t.Fatalf("Omförsegling utan Force gav %v, förväntade ErrAlreadySealed", err)
	}
	if _, err := Seal(dir, signer, Options{Force: true}); err != nil {
		t.Fatalf("Omförsegling med Force misslyckades: %v", err)
	}
}

// TestSealSignatureVerifies kontrollerar hela kedjan: signaturen ska vara
// giltig för manifestet och varje hash i manifestet ska stämma med filen.
func TestSealSignatureVerifies(t *testing.T) {
	dir := makeDir(t, map[string]string{
		"protokoll.pdf":     "pdf-innehåll",
		"bilagor/bilaga.md": "bilaga",
	})
	if _, err := Seal(dir, testSigner(t), Options{}); err != nil {
		t.Fatal(err)
	}

	pub, err := os.Open(filepath.Join(dir, PublicKeyName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pub.Close() }()
	keyring, err := openpgp.ReadArmoredKeyRing(pub)
	if err != nil {
		t.Fatalf("Kunde inte läsa %s: %v", PublicKeyName, err)
	}

	manifest, err := os.Open(filepath.Join(dir, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = manifest.Close() }()
	sig, err := os.Open(filepath.Join(dir, SignatureName))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sig.Close() }()

	if _, err := openpgp.CheckArmoredDetachedSignature(keyring, manifest, sig, nil); err != nil {
		t.Fatalf("Signaturen kunde inte verifieras: %v", err)
	}

	matches := manifestLine.FindAllStringSubmatch(readManifest(t, dir), -1)
	if len(matches) != 3 {
		t.Fatalf("Förväntade 3 filer i manifestet, fick %d", len(matches))
	}
	for _, m := range matches {
		got, err := HashFile(filepath.Join(dir, filepath.FromSlash(m[1])))
		if err != nil {
			t.Fatal(err)
		}
		if got != m[2] {
			t.Errorf("Hash för %s stämmer inte: manifest %s, fil %s", m[1], m[2], got)
		}
	}
}

// TestSealFailureKeepsPreviousSeal simulerar ett signeringsfel vid
// omförsegling och kontrollerar att den tidigare förseglingen finns kvar
// oförändrad och att inga temporära filer lämnas kvar.
func TestSealFailureKeepsPreviousSeal(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	if _, err := Seal(dir, testSigner(t), Options{}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, TimestampName), []byte("tidsstämpel"), 0o644); err != nil {
		t.Fatal(err)
	}

	sealFiles := []string{ManifestName, SignatureName, TimestampName, PublicKeyName}
	before := map[string][]byte{}
	for _, name := range sealFiles {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		before[name] = data
	}

	// Ny fil gör att ett nytt manifest skulle skilja sig från det gamla.
	if err := os.WriteFile(filepath.Join(dir, "b.pdf"), []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}

	// En krypterad privatnyckel gör att signeringen misslyckas.
	locked := loadTestEntity(t)
	if err := locked.EncryptPrivateKeys([]byte("pin"), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Seal(dir, NewEntitySigner(locked), Options{Force: true}); err == nil {
		t.Fatal("Seal lyckades trots att signeringen borde misslyckas")
	}

	for _, name := range sealFiles {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s försvann efter misslyckad omförsegling: %v", name, err)
		}
		if string(data) != string(before[name]) {
			t.Errorf("%s ändrades trots att omförseglingen misslyckades", name)
		}
	}
	assertNoTempFiles(t, dir)
}

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tempPrefix) {
			t.Errorf("temporär fil lämnades kvar: %s", e.Name())
		}
	}
}

func TestSealIgnoresLeftoverTempFiles(t *testing.T) {
	dir := makeDir(t, map[string]string{
		"a.pdf":             "a",
		tempPrefix + "1234": "rester från avbruten försegling",
	})
	if _, err := Seal(dir, testSigner(t), Options{}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readManifest(t, dir), tempPrefix) {
		t.Error("Manifestet innehåller en temporär förseglingsfil")
	}
}

func TestSealRemovesStaleTimestamp(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	signer := testSigner(t)
	if _, err := Seal(dir, signer, Options{}); err != nil {
		t.Fatal(err)
	}
	otsPath := filepath.Join(dir, TimestampName)
	if err := os.WriteFile(otsPath, []byte("gammal"), 0o644); err != nil {
		t.Fatal(err)
	}
	zipPath := filepath.Join(filepath.Dir(dir), "paket.zip")
	if _, err := Seal(dir, signer, Options{Force: true, ZIPPath: zipPath}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(otsPath); !os.IsNotExist(err) {
		t.Error("Gammal .ots-fil ligger kvar efter omförsegling")
	}
	for _, name := range zipNames(t, zipPath) {
		if strings.HasSuffix(name, ".ots") {
			t.Error("ZIP innehåller en gammal .ots-fil")
		}
	}
}

func zipNames(t *testing.T, zipPath string) []string {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("Kunde inte öppna ZIP: %v", err)
	}
	defer func() { _ = zr.Close() }()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	return names
}

func TestSealZIP(t *testing.T) {
	dir := makeDir(t, map[string]string{
		"a.pdf":             "a",
		"bilagor/b.pdf":     "b",
		"bilagor/.DS_Store": "skräp",
		"utkast.tmp":        "tmp",
	})
	zipPath := filepath.Join(filepath.Dir(dir), "paket.zip")
	res, err := Seal(dir, testSigner(t), Options{
		ZIPPath: zipPath,
		Exclude: func(rel string) bool { return strings.HasSuffix(rel, ".tmp") },
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.ZIPPath != zipPath {
		t.Errorf("ZIPPath = %q, förväntade %q", res.ZIPPath, zipPath)
	}
	want := []string{ManifestName, SignatureName, PublicKeyName, "a.pdf", "bilagor/b.pdf"}
	slices.Sort(want)
	if got := zipNames(t, zipPath); !slices.Equal(got, want) {
		t.Errorf("ZIP innehåller %v, förväntade %v", got, want)
	}
	assertNoTempFiles(t, filepath.Dir(zipPath))
}

func TestSealRejectsZIPInsideDir(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	if _, err := Seal(dir, testSigner(t), Options{ZIPPath: filepath.Join(dir, "paket.zip")}); err == nil {
		t.Fatal("Seal accepterade ett ZIP-arkiv i mappen som förseglas")
	}
	if _, err := os.Stat(filepath.Join(dir, SignatureName)); !os.IsNotExist(err) {
		t.Error("Mappen förseglades trots ogiltig ZIP-sökväg")
	}
}

func TestSealOTSMissingIsWarning(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	res, err := Seal(dir, testSigner(t), Options{OTS: true})
	if err != nil {
		t.Fatalf("Seal misslyckades när ots saknas: %v", err)
	}
	if res.Timestamped || len(res.Warnings) == 0 {
		t.Errorf("Förväntade en varning och ingen tidsstämpel, fick %+v", res)
	}
}

func TestSealIsQuietWithoutLog(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	_, sealErr := Seal(dir, testSigner(t), Options{})
	os.Stdout = stdout
	_ = w.Close()
	out, _ := io.ReadAll(r)
	_ = r.Close()
	if sealErr != nil {
		t.Fatal(sealErr)
	}
	if len(out) != 0 {
		t.Errorf("Seal skrev till stdout: %q", out)
	}
}

func TestSealRequiresSigner(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	if _, err := Seal(dir, nil, Options{}); err == nil {
		t.Fatal("Seal accepterade en saknad signerare")
	}
}
