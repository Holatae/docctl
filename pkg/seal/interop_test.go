package seal

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gpgEnv är en isolerad gpg-miljö för tester.
type gpgEnv struct {
	gpg  string
	home string
}

func newGPGEnv(t *testing.T) *gpgEnv {
	t.Helper()
	gpg, err := exec.LookPath("gpg")
	if err != nil {
		t.Skip("gpg saknas på PATH")
	}
	// En kort sökväg till GNUPGHOME undviker gpg:s gräns för socketsökvägar.
	home, err := os.MkdirTemp("", "gpg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = exec.Command("gpgconf", "--homedir", home, "--kill", "all").Run()
		_ = os.RemoveAll(home)
	})
	if err := os.Chmod(home, 0o700); err != nil {
		t.Fatal(err)
	}
	return &gpgEnv{gpg: gpg, home: home}
}

func (g *gpgEnv) run(t *testing.T, dir string, stdin string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(g.gpg, append([]string{"--batch", "--homedir", g.home}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// extractSums är kommandot som README och docs/manifest-format.md beskriver
// för att plocka ut filförteckningen ur manifestet i sha256sum-format.
const extractSums = "awk '/^```$/{f=0} f; /^```sha256sums$/{f=1}' ATTESTATION.md"

// TestSealInteropWithExternalTools verifierar ett förseglat arkiv med
// verktyg utanför docctl, på samma sätt som en mottagare skulle göra:
// gpg --verify för signaturen och sha256sum -c för filerna i manifestet.
func TestSealInteropWithExternalTools(t *testing.T) {
	for _, tool := range []string{"sha256sum", "awk", "sh"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s saknas på PATH", tool)
		}
	}
	g := newGPGEnv(t)

	dir := makeDir(t, map[string]string{
		"protokoll.pdf":              "pdf-innehåll",
		"bilagor/budget 2025.pdf":    "budget",
		"årsmöte `utkast`.pdf":       "backticks och å",
		"bilagor/underlag/bilaga.md": "bilaga",
	})
	if _, err := Seal(dir, testSigner(t), Options{}); err != nil {
		t.Fatal(err)
	}

	if out, err := g.run(t, dir, "", "--import", PublicKeyName); err != nil {
		t.Fatalf("gpg --import misslyckades: %v\n%s", err, out)
	}
	if out, err := g.run(t, dir, "", "--verify", SignatureName, ManifestName); err != nil {
		t.Fatalf("gpg --verify godkände inte signaturen: %v\n%s", err, out)
	} else if !strings.Contains(out, "Good signature") {
		t.Fatalf("gpg --verify rapporterade ingen giltig signatur:\n%s", out)
	}

	runSum := func() (string, error) {
		cmd := exec.Command("sh", "-c", extractSums+" | sha256sum --strict -c -")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	out, err := runSum()
	if err != nil {
		t.Fatalf("sha256sum -c misslyckades: %v\n%s", err, out)
	}
	if n := strings.Count(out, ": OK"); n != 5 {
		t.Fatalf("sha256sum kontrollerade %d filer, förväntade 5:\n%s", n, out)
	}

	// En ändrad fil ska upptäckas av båda kontrollerna.
	if err := os.WriteFile(filepath.Join(dir, "protokoll.pdf"), []byte("manipulerad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := runSum(); err == nil {
		t.Error("sha256sum -c upptäckte inte en ändrad fil")
	}
	manifest := filepath.Join(dir, ManifestName)
	data, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, append(data, []byte("\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := g.run(t, dir, "", "--verify", SignatureName, ManifestName); err == nil {
		t.Error("gpg --verify godkände ett ändrat manifest")
	}
}

// TestSealWithGPGSigner förseglar med en nyckel i gpg i stället för en
// docctl-nyckelfil och kontrollerar att resultatet går att verifiera.
func TestSealWithGPGSigner(t *testing.T) {
	g := newGPGEnv(t)
	if out, err := g.run(t, "", testPrivateKey, "--import"); err != nil {
		t.Fatalf("kunde inte importera testnyckeln: %v\n%s", err, out)
	}
	want := NewEntitySigner(loadTestEntity(t)).Fingerprint()

	signer, err := NewGPGSigner(want, g.gpg, g.home)
	if err != nil {
		t.Fatalf("NewGPGSigner: %v", err)
	}
	if signer.Fingerprint() != want {
		t.Errorf("Fingerprint = %s, förväntade %s", signer.Fingerprint(), want)
	}

	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	res, err := Seal(dir, signer, Options{})
	if err != nil {
		t.Fatalf("Seal med gpg misslyckades: %v", err)
	}
	if res.Fingerprint != want {
		t.Errorf("Result.Fingerprint = %s, förväntade %s", res.Fingerprint, want)
	}
	if out, err := g.run(t, dir, "", "--verify", SignatureName, ManifestName); err != nil {
		t.Fatalf("gpg --verify godkände inte signaturen: %v\n%s", err, out)
	}
}

func TestNewGPGSignerUnknownKey(t *testing.T) {
	g := newGPGEnv(t)
	if _, err := NewGPGSigner("0000000000000000000000000000000000000000", g.gpg, g.home); err == nil {
		t.Fatal("NewGPGSigner accepterade en nyckel som inte finns")
	}
}

func TestParsePrimaryFingerprints(t *testing.T) {
	out := []byte(`sec:u:255:22:A15BE32DEB2C51A0:1777656620:::u:::scSC:::+:::ed25519:::0:
fpr:::::::::B45B67818018218AC5A689EAA15BE32DEB2C51A0:
grp:::::::::0000:
uid:u::::1777656620::AAAA::test <test@test.test>::::::::::0:
ssb:u:255:18:1111111111111111:1777656620::::::e:::+:::cv25519::
fpr:::::::::2222222222222222222222222222222222222222:
`)
	got := parsePrimaryFingerprints(out)
	if len(got) != 1 || got[0] != "B45B67818018218AC5A689EAA15BE32DEB2C51A0" {
		t.Errorf("parsePrimaryFingerprints = %v", got)
	}
}

// TestMultiSignerInteropWithExternalTools verifierar ett arkiv med flera
// signerare med gpg och sha256sum, så som docs/manifest-format.md beskriver.
func TestMultiSignerInteropWithExternalTools(t *testing.T) {
	for _, tool := range []string{"sha256sum", "awk", "sh"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s saknas på PATH", tool)
		}
	}
	g := newGPGEnv(t)
	people := board(t)
	dir := preparedDir(t, people)
	signAll(t, dir, people)

	for _, p := range people {
		if out, err := g.run(t, dir, "", "--import", filepath.FromSlash(KeyPath(p.fp()))); err != nil {
			t.Fatalf("gpg --import misslyckades: %v\n%s", err, out)
		}
	}
	for _, p := range people {
		out, err := g.run(t, dir, "", "--verify", filepath.FromSlash(SignaturePath(p.fp())), ManifestName)
		if err != nil || !strings.Contains(out, "Good signature") {
			t.Fatalf("gpg --verify godkände inte %s: %v\n%s", p.name(), err, out)
		}
	}

	cmd := exec.Command("sh", "-c", extractSums+" | sha256sum --strict -c -")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("sha256sum -c misslyckades: %v\n%s", err, out)
	}
	if n, want := strings.Count(string(out), ": OK"), len(meetingFiles())+len(people); n != want {
		t.Fatalf("sha256sum kontrollerade %d filer, förväntade %d:\n%s", n, want, out)
	}

	// En signatur från en person ska inte godkännas för en annan.
	sig := filepath.Join(dir, filepath.FromSlash(SignaturePath(people[0].fp())))
	data, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestName), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := g.run(t, dir, "", "--verify", sig, ManifestName); err == nil {
		t.Error("gpg --verify godkände ett ändrat manifest")
	}
}
