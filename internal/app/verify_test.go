package app

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Holatae/docctl/pkg/seal"
)

// sealedArchive förseglar ett arkiv med testnyckeln och returnerar
// källor-mappen, arkiv-mappen och nyckelns fingeravtryck.
func sealedArchive(t *testing.T, files map[string]string) (string, string, string) {
	t.Helper()
	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), files)
	if err := doSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	return kallorDir, arkivDir, seal.NewEntitySigner(entity).Fingerprint()
}

func TestDoVerifyTrusted(t *testing.T) {
	kallorDir, arkivDir, fp := sealedArchive(t, map[string]string{"a.pdf": "a"})
	for _, path := range []string{arkivDir, kallorDir, filepath.Dir(arkivDir)} {
		var out bytes.Buffer
		if err := DoVerify(path, VerifyOptions{Fingerprints: []string{fp}}, &out); err != nil {
			t.Fatalf("DoVerify(%s): %v\n%s", path, err, out.String())
		}
		if !strings.Contains(out.String(), "✅ GODKÄNT") || !strings.Contains(out.String(), FormatFingerprint(fp)) {
			t.Errorf("Oväntad rapport för %s:\n%s", path, out.String())
		}
	}
}

func TestDoVerifyWithoutFingerprintWarns(t *testing.T) {
	_, arkivDir, _ := sealedArchive(t, map[string]string{"a.pdf": "a"})
	var out bytes.Buffer
	if err := DoVerify(arkivDir, VerifyOptions{}, &out); err != nil {
		t.Fatalf("DoVerify: %v", err)
	}
	if !strings.Contains(out.String(), "KAN INTE FASTSTÄLLAS") || !strings.Contains(out.String(), "--fingerprint") {
		t.Errorf("Rapporten varnar inte för saknad betrodd källa:\n%s", out.String())
	}
	out.Reset()
	err := DoVerify(arkivDir, VerifyOptions{Strict: true}, &out)
	if !errors.Is(err, ErrVerificationIndeterminate) {
		t.Fatalf("DoVerify med Strict = %v, förväntade ErrVerificationIndeterminate", err)
	}
}

func TestDoVerifyStrictTrusted(t *testing.T) {
	_, arkivDir, fp := sealedArchive(t, map[string]string{"a.pdf": "a"})
	var out bytes.Buffer
	if err := DoVerify(arkivDir, VerifyOptions{Fingerprints: []string{fp}, Strict: true}, &out); err != nil {
		t.Fatalf("DoVerify: %v\n%s", err, out.String())
	}
	for _, want := range []string{"✅ Dokumentintegritet", "✅ Signatur", "✅ Signerarens identitet", "❔ Tidsbevis"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("rapporten saknar %q:\n%s", want, out.String())
		}
	}
}

func TestDoVerifyModified(t *testing.T) {
	_, arkivDir, fp := sealedArchive(t, map[string]string{"a.pdf": "a"})
	if err := os.WriteFile(filepath.Join(arkivDir, "a.pdf"), []byte("ändrad"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := DoVerify(arkivDir, VerifyOptions{Fingerprints: []string{fp}}, &out)
	if !errors.Is(err, ErrVerificationFailed) {
		t.Fatalf("DoVerify = %v, förväntade ErrVerificationFailed", err)
	}
	if !strings.Contains(out.String(), "ändrad: a.pdf") || !strings.Contains(out.String(), "UNDERKÄNT") {
		t.Errorf("Rapporten visar inte den ändrade filen:\n%s", out.String())
	}
}

func TestDoVerifyKeyring(t *testing.T) {
	_, arkivDir, _ := sealedArchive(t, map[string]string{"a.pdf": "a"})
	keyring := filepath.Join(t.TempDir(), "betrodda.asc")
	pub, err := os.ReadFile(filepath.Join(arkivDir, seal.PublicKeyName))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyring, pub, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := DoVerify(arkivDir, VerifyOptions{KeyringPath: keyring}, &out); err != nil {
		t.Fatalf("DoVerify: %v\n%s", err, out.String())
	}
	if err := DoVerify(arkivDir, VerifyOptions{KeyringPath: filepath.Join(t.TempDir(), "saknas.asc")}, &out); err == nil {
		t.Error("DoVerify accepterade en nyckelring som inte finns")
	}
}

func TestDoVerifyZIP(t *testing.T) {
	entity := loadTestEntity(t)
	root := t.TempDir()
	makeWorkspace(t, root, Settings{CreateZIP: true})
	kallorDir, _ := makeArchive(t, root, map[string]string{"a.pdf": "a"})
	if err := doSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	zipPath := filepath.Join(root, "möte", "möte_Arkivpaket.zip")
	fp := seal.NewEntitySigner(entity).Fingerprint()
	if err := DoVerify(zipPath, VerifyOptions{Fingerprints: []string{fp}}, &out); err != nil {
		t.Fatalf("DoVerify(zip): %v\n%s", err, out.String())
	}
}

func TestDoVerifyNotSealed(t *testing.T) {
	kallorDir, _ := makeArchive(t, t.TempDir(), map[string]string{"a.pdf": "a"})
	var out bytes.Buffer
	if err := DoVerify(kallorDir, VerifyOptions{}, &out); err == nil {
		t.Fatal("DoVerify godkände ett arkiv som inte är förseglat")
	}
}

func TestDoVerifyRejectsShortFingerprint(t *testing.T) {
	_, arkivDir, fp := sealedArchive(t, map[string]string{"a.pdf": "a"})
	var out bytes.Buffer
	if err := DoVerify(arkivDir, VerifyOptions{Fingerprints: []string{fp[len(fp)-8:]}}, &out); err == nil {
		t.Fatal("DoVerify accepterade ett kort fingeravtryck")
	}
}

func TestFormatFingerprint(t *testing.T) {
	got := FormatFingerprint("B45B67818018218AC5A689EAA15BE32DEB2C51A0")
	want := "B45B 6781 8018 218A C5A6  89EA A15B E32D EB2C 51A0"
	if got != want {
		t.Errorf("FormatFingerprint = %q, förväntade %q", got, want)
	}
}

func TestDoVerifyZIPLimitHint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bomb.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("nollor.bin")
	_, _ = w.Write(bytes.Repeat([]byte{0}, 4<<20))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	var out bytes.Buffer
	err = DoVerify(path, VerifyOptions{}, &out)
	if err == nil || !strings.Contains(err.Error(), "--no-zip-limits") {
		t.Fatalf("förväntade en hänvisning till --no-zip-limits, fick %v", err)
	}
	err = DoVerify(path, VerifyOptions{NoZIPLimits: true}, &out)
	if err == nil || strings.Contains(err.Error(), "säkerhetsgräns") {
		t.Fatalf("gränserna stängdes inte av: %v", err)
	}
}
