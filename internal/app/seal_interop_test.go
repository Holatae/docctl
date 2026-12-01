package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestSealInteropWithExternalTools verifierar ett förseglat arkiv med
// verktyg utanför docctl, på samma sätt som en mottagare skulle göra:
// gpg --verify för signaturen och sha256sum -c för filerna i manifestet.
func TestSealInteropWithExternalTools(t *testing.T) {
	gpg, err := exec.LookPath("gpg")
	if err != nil {
		t.Skip("gpg saknas på PATH")
	}
	sha256sum, err := exec.LookPath("sha256sum")
	if err != nil {
		t.Skip("sha256sum saknas på PATH")
	}

	entity := loadTestEntity(t)
	kallorDir, arkivDir := makeArchive(t, t.TempDir(), map[string]string{
		"protokoll.pdf":              "pdf-innehåll",
		"bilagor/budget 2025.pdf":    "budget",
		"bilagor/underlag/bilaga.md": "bilaga",
	})
	if err := DoSeal(kallorDir, entity, false); err != nil {
		t.Fatal(err)
	}

	// En kort sökväg till GNUPGHOME undviker gpg:s gräns för socketsökvägar.
	home, err := os.MkdirTemp("", "gpg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}

	run := func(dir, name string, args ...string) (string, error) {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GNUPGHOME="+home, "LC_ALL=C")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	if out, err := run(arkivDir, gpg, "--batch", "--import", "PUBLIC_KEY.asc"); err != nil {
		t.Fatalf("gpg --import misslyckades: %v\n%s", err, out)
	}
	if out, err := run(arkivDir, gpg, "--batch", "--verify", "ATTESTATION.md.sig", "ATTESTATION.md"); err != nil {
		t.Fatalf("gpg --verify godkände inte signaturen: %v\n%s", err, out)
	} else if !strings.Contains(out, "Good signature") {
		t.Fatalf("gpg --verify rapporterade ingen giltig signatur:\n%s", out)
	}

	// Gör om manifestet till sha256sum-format ("hash  sökväg").
	re := regexp.MustCompile("- `([^`]+)` \\(SHA-256: `([0-9a-f]{64})`\\)")
	matches := re.FindAllStringSubmatch(readManifest(t, arkivDir), -1)
	if len(matches) != 4 {
		t.Fatalf("förväntade 4 filer i manifestet, fick %d", len(matches))
	}
	var sums strings.Builder
	for _, m := range matches {
		sums.WriteString(m[2] + "  " + m[1] + "\n")
	}
	sumsFile := filepath.Join(t.TempDir(), "SHA256SUMS")
	if err := os.WriteFile(sumsFile, []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := run(arkivDir, sha256sum, "-c", sumsFile); err != nil {
		t.Fatalf("sha256sum -c misslyckades: %v\n%s", err, out)
	}

	// En ändrad fil ska upptäckas av båda kontrollerna.
	if err := os.WriteFile(filepath.Join(arkivDir, "protokoll.pdf"), []byte("manipulerad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run(arkivDir, sha256sum, "-c", sumsFile); err == nil {
		t.Error("sha256sum -c upptäckte inte en ändrad fil")
	}
	manifest := filepath.Join(arkivDir, "ATTESTATION.md")
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, append(data, []byte("- `extra.pdf`\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := run(arkivDir, gpg, "--batch", "--verify", "ATTESTATION.md.sig", "ATTESTATION.md"); err == nil {
		t.Error("gpg --verify godkände ett ändrat manifest")
	}
}
