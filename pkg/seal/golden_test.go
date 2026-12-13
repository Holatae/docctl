package seal

import (
	"encoding/json"
	"flag"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// Testarkiven i testdata/golden är skapade en gång och checkas in. De visar
// att varje formatversion som docctl någon gång har skrivit fortfarande går
// att verifiera, och med samma resultat. Ändra dem aldrig för att få ett
// test att gå igenom: ett ändrat resultat betyder att verifieringen av
// befintliga arkiv har ändrats.
//
// Arkiven skapas om med
//
//	go test ./pkg/seal -run TestGolden -update-golden
//
// men bara när ett nytt testfall läggs till. Befintliga arkiv skrivs inte
// över (ta bort mappen först om det verkligen behövs).

var updateGolden = flag.Bool("update-golden", false, "skapa testarkiv som saknas i testdata/golden")

const goldenDir = "testdata/golden"

// goldenCase beskriver ett testarkiv och förväntat resultat.
type goldenCase struct {
	// Path är arkivets mapp eller ZIP-fil, relativt goldenDir.
	Path string `json:"path"`
	// Description förklarar vad arkivet testar.
	Description string `json:"description"`
	// Trusted är de fingeravtryck som anges som betrodda vid verifieringen.
	Trusted []string `json:"trusted"`
	// OK och Outcome är förväntat resultat med Trusted.
	OK      bool    `json:"ok"`
	Outcome Outcome `json:"outcome"`
	// FilesOK är förväntat antal filer som stämmer.
	FilesOK int `json:"files_ok"`
	// FormatVersion är manifestets formatversion.
	FormatVersion int `json:"format_version"`
}

var goldenSealedAt = time.Date(2026, 6, 1, 12, 0, 0, 0, time.FixedZone("CEST", 2*3600))

func goldenFiles() map[string]string {
	return map[string]string{
		"protokoll.pdf":             "%PDF-1.7 testprotokoll\n",
		"protokoll.html":            "<p>Protokoll fört vid styrelsemöte</p>\n",
		"bilagor/budget.pdf":        "%PDF-1.7 budget\n",
		"bilagor/Årsberättelse.txt": "Verksamhetsåret 2025 – med å, ä och ö i namnet\n",
	}
}

func TestGoldenArchives(t *testing.T) {
	if *updateGolden {
		generateGolden(t)
	}
	cases := readGoldenCases(t)
	if len(cases) == 0 {
		t.Fatal("inga testarkiv hittades")
	}
	for _, c := range cases {
		t.Run(c.Path, func(t *testing.T) {
			path := filepath.Join(goldenDir, filepath.FromSlash(c.Path))
			r := mustVerify(t, path, VerifyOptions{TrustedFingerprints: c.Trusted})
			if r.OK() != c.OK || r.Outcome() != c.Outcome {
				t.Errorf("OK=%v Outcome=%q, förväntade OK=%v Outcome=%q\nkontroller: %+v\nproblem: %v",
					r.OK(), r.Outcome(), c.OK, c.Outcome, r.Checks, r.Problems)
			}
			if r.FilesOK != c.FilesOK {
				t.Errorf("FilesOK = %d, förväntade %d", r.FilesOK, c.FilesOK)
			}
			if r.Manifest == nil || r.Manifest.FormatVersion != c.FormatVersion {
				t.Errorf("fel formatversion: %+v", r.Manifest)
			}

			// Utan betrodda fingeravtryck kan identiteten aldrig godkännas.
			r = mustVerify(t, path, VerifyOptions{})
			if r.Outcome() == OutcomePassed {
				t.Error("godkänt utan betrott fingeravtryck")
			}
			if c.OK && !r.OK() {
				t.Errorf("OK() ska inte bero på betrodda fingeravtryck: %v", r.Problems)
			}
		})
	}
}

// TestGoldenTampered ändrar en kopia av varje komplett testarkiv i mappform
// och kontrollerar att ändringen upptäcks.
func TestGoldenTampered(t *testing.T) {
	for _, c := range readGoldenCases(t) {
		if !c.OK || strings.HasSuffix(c.Path, ".zip") {
			continue
		}
		t.Run(c.Path, func(t *testing.T) {
			for _, tamper := range []struct {
				name string
				do   func(dir string) error
			}{
				{"ändrad fil", func(dir string) error {
					return os.WriteFile(filepath.Join(dir, "protokoll.pdf"), []byte("ändrad"), 0o644)
				}},
				{"borttagen bilaga", func(dir string) error {
					return os.Remove(filepath.Join(dir, "bilagor", "budget.pdf"))
				}},
				{"tillagd fil", func(dir string) error {
					return os.WriteFile(filepath.Join(dir, "extra.pdf"), []byte("x"), 0o644)
				}},
			} {
				dir := copyTree(t, filepath.Join(goldenDir, filepath.FromSlash(c.Path)))
				if err := tamper.do(dir); err != nil {
					t.Fatal(err)
				}
				r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: c.Trusted})
				if r.OK() || r.Outcome() != OutcomeFailed {
					t.Errorf("%s upptäcktes inte: OK=%v Outcome=%q", tamper.name, r.OK(), r.Outcome())
				}
			}
		})
	}
}

// TestGoldenGPGInterop kontrollerar att gpg kan verifiera signaturerna i
// testarkiven, så att de går att kontrollera utan docctl.
func TestGoldenGPGInterop(t *testing.T) {
	if _, err := exec.LookPath("gpg"); err != nil {
		t.Skip("gpg saknas")
	}
	for _, c := range readGoldenCases(t) {
		if !c.OK || strings.HasSuffix(c.Path, ".zip") {
			continue
		}
		t.Run(c.Path, func(t *testing.T) {
			dir := filepath.Join(goldenDir, filepath.FromSlash(c.Path))
			home := t.TempDir()
			var sigs [][2]string // signatur, publik nyckel
			if c.FormatVersion == FormatVersionMultiSigner {
				for _, fp := range c.Trusted {
					sigs = append(sigs, [2]string{SignaturePath(fp), KeyPath(fp)})
				}
			} else {
				sigs = append(sigs, [2]string{SignatureName, PublicKeyName})
			}
			for _, s := range sigs {
				gpg(t, home, "--import", filepath.Join(dir, filepath.FromSlash(s[1])))
				gpg(t, home, "--verify", filepath.Join(dir, filepath.FromSlash(s[0])), filepath.Join(dir, ManifestName))
			}
		})
	}
}

func gpg(t *testing.T, home string, args ...string) {
	t.Helper()
	cmd := exec.Command("gpg", append([]string{"--batch", "--homedir", home}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gpg %v: %v\n%s", args, err, out)
	}
}

func readGoldenCases(t *testing.T) []goldenCase {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(goldenDir, "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []goldenCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	return cases
}

func copyTree(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// generateGolden skapar de testarkiv som saknas och skriver cases.json.
func generateGolden(t *testing.T) {
	t.Helper()
	cases := map[string]goldenCase{}
	if data, err := os.ReadFile(filepath.Join(goldenDir, "cases.json")); err == nil {
		var existing []goldenCase
		if err := json.Unmarshal(data, &existing); err != nil {
			t.Fatal(err)
		}
		for _, c := range existing {
			cases[c.Path] = c
		}
	}

	a := timedSigner{NewEntitySigner(loadTestEntity(t)), goldenSealedAt}
	seal := func(dir string, opts Options) {
		opts.Now = func() time.Time { return goldenSealedAt }
		opts.Generator = "docctl golden"
		opts.Metadata = []MetadataField{{"organization", "Testföreningen"}, {"organization-number", "802000-0000"}}
		if _, err := Seal(dir, a, opts); err != nil {
			t.Fatal(err)
		}
	}
	add := func(c goldenCase, create func(path string)) {
		path := filepath.Join(goldenDir, filepath.FromSlash(c.Path))
		if _, err := os.Stat(path); err == nil {
			return
		}
		create(path)
		cases[c.Path] = c
		t.Logf("skapade %s", c.Path)
	}
	writeFiles := func(dir string) {
		for name, content := range goldenFiles() {
			p := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	files := len(goldenFiles())

	add(goldenCase{Path: "v0-aldre-format", Description: "Manifest i det äldre formatet utan formatversion (före docctl-format 1)",
		Trusted: []string{a.Fingerprint()}, OK: true, Outcome: OutcomePassed, FilesOK: files + 1, FormatVersion: 0},
		func(dir string) {
			writeFiles(dir)
			writeLegacySeal(t, dir, a)
		})

	add(goldenCase{Path: "v1-en-signerare", Description: "Formatversion 1, signerad med go-crypto (Ed25519)",
		Trusted: []string{a.Fingerprint()}, OK: true, Outcome: OutcomePassed, FilesOK: files + 1, FormatVersion: 1},
		func(dir string) {
			writeFiles(dir)
			seal(dir, Options{})
		})

	add(goldenCase{Path: "v1-arkivpaket.zip", Description: "Formatversion 1 som ZIP-arkivpaket",
		Trusted: []string{a.Fingerprint()}, OK: true, Outcome: OutcomePassed, FilesOK: files + 1, FormatVersion: 1},
		func(zipPath string) {
			dir := t.TempDir()
			writeFiles(dir)
			seal(dir, Options{ZIPPath: zipPath})
		})

	if _, err := exec.LookPath("gpg"); err == nil {
		home := t.TempDir()
		gpg(t, home, "--passphrase", "", "--quick-gen-key", "Gpg Testperson <gpg@example.org>", "ed25519", "sign", "never")
		g, err := NewGPGSigner("gpg@example.org", "", home)
		if err != nil {
			t.Fatal(err)
		}
		add(goldenCase{Path: "v1-gnupg", Description: "Formatversion 1, signerad med GnuPG via GPGSigner",
			Trusted: []string{g.Fingerprint()}, OK: true, Outcome: OutcomePassed, FilesOK: files + 1, FormatVersion: 1},
			func(dir string) {
				writeFiles(dir)
				if _, err := Seal(dir, g, Options{Generator: "docctl golden"}); err != nil {
					t.Fatal(err)
				}
			})
	} else {
		t.Log("gpg saknas, v1-gnupg skapas inte")
	}

	people := []person{newPerson(t, "Anna Andersson", "Mötesordförande"), newPerson(t, "Bertil Berg", "Justerare")}
	prepare := func(dir string) {
		writeFiles(dir)
		if _, err := Prepare(dir, specs(people), PrepareOptions{
			Now:       func() time.Time { return goldenSealedAt },
			Generator: "docctl golden",
		}); err != nil {
			t.Fatal(err)
		}
	}
	signAt := func(dir string, p person) {
		s := timedSigner{NewEntitySigner(p.entity), goldenSealedAt.Add(time.Hour)}
		if _, err := Sign(dir, s, SignOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	add(goldenCase{Path: "v2-alla-har-signerat", Description: "Formatversion 2 med två signerare som båda har signerat",
		Trusted: fps(people), OK: true, Outcome: OutcomePassed, FilesOK: files + 2, FormatVersion: 2},
		func(dir string) {
			prepare(dir)
			signAt(dir, people[0])
			signAt(dir, people[1])
		})
	add(goldenCase{Path: "v2-en-saknas", Description: "Formatversion 2 där den andra signeraren inte har signerat",
		Trusted: fps(people), OK: false, Outcome: OutcomeIndeterminate, FilesOK: files + 2, FormatVersion: 2},
		func(dir string) {
			prepare(dir)
			signAt(dir, people[0])
		})

	var list []goldenCase
	for _, c := range cases {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(goldenDir, "cases.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// writeLegacySeal skriver ett manifest i det äldre formatet (version 0) och
// signerar det, som docctl gjorde före formatversion 1.
func writeLegacySeal(t *testing.T, dir string, s Signer) {
	t.Helper()
	pub, err := s.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, PublicKeyName), pub, 0o644); err != nil {
		t.Fatal(err)
	}
	var paths []string
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		paths = append(paths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(paths)
	var m strings.Builder
	m.WriteString("# Arkivmanifest\n\n**Förseglat:** 2025-05-05 12:00:00\n\nUndertecknad intygar att nedanstående filer är korrekta.\n\n### Arkivinnehåll:\n")
	for _, rel := range paths {
		sum, err := HashFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		m.WriteString("- `" + rel + "` (SHA-256: `" + sum + "`)\n")
	}
	sig, err := s.SignDetached([]byte(m.String()))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(m.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, SignatureName), sig, 0o644); err != nil {
		t.Fatal(err)
	}
}
