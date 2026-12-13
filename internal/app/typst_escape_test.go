package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Holatae/docctl/internal/assets"
	"github.com/Holatae/docctl/internal/keys"
)

// Värden som skulle bryta en Typst-sträng eller köras som kod om de
// klistrades in oescapade.
const (
	trickyOrgName = `Föreningen "Ljus" \ ] #panic("injicerad") $x$ @ref`
	trickyName    = `#panic("injicerad i namn") ] *fet* _kursiv_`
)

func requireTypst(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("typst"); err != nil {
		t.Skip("typst saknas på PATH")
	}
}

func TestTypstStringContent(t *testing.T) {
	cases := map[string]string{
		`vanlig text`: `vanlig text`,
		`"citat"`:     `\"citat\"`,
		`a\b`:         `a\\b`,
		"rad\nny":     `rad\nny`,
		"a\x01b":      `a\u{1}b`,
	}
	for in, want := range cases {
		if got := typstStringContent(in); got != want {
			t.Errorf("typstStringContent(%q) = %q, vill ha %q", in, got, want)
		}
	}
}

func TestOrgTemplateEscapesValues(t *testing.T) {
	requireTypst(t)
	cwd := t.TempDir()
	if err := FirstTimeRun(filepath.Join(cwd, ".tooling"), cwd, assets.Files); err != nil {
		t.Fatal(err)
	}
	orgNumber := `802000-1234 "x" \`
	if err := CreateOrganization(cwd, "Ljus", trickyOrgName, orgNumber); err != nil {
		t.Fatal(err)
	}

	// Kompilera en fil som importerar org-mallen och jämför värdena med
	// originalen, som skickas in som data.
	check := filepath.Join(cwd, "check.typ")
	src := `#import "Ljus/mallar/Ljus.typ": org_namn, org_nummer
#assert.eq(org_namn, sys.inputs.namn)
#assert.eq(org_nummer, sys.inputs.nummer)
ok
`
	if err := os.WriteFile(check, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	err := RunCmd("typst", "compile",
		"--input", "namn="+trickyOrgName,
		"--input", "nummer="+orgNumber,
		check, filepath.Join(cwd, "check.pdf"))
	if err != nil {
		t.Fatalf("org-mallen gav fel värden eller kompilerade inte: %v", err)
	}
}

func TestGenerateKeyContractWithSpecialCharacters(t *testing.T) {
	requireTypst(t)
	cwd := t.TempDir()
	if err := FirstTimeRun(filepath.Join(cwd, ".tooling"), cwd, assets.Files); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(t.TempDir(), "keys")

	expires := time.Date(2030, 1, 2, 0, 0, 0, 0, time.UTC)
	meta := keys.KeyMeta{
		OrgID:       "Ljus",
		Fingerprint: "B45B67818018218AC5A689EAA15BE32DABCD1234",
		ShortFP:     "ABCD1234",
		Name:        trickyName,
		Label:       `Ordförande [2025] #read("../.tooling/config.yaml")`,
		Email:       `test+"x"@example.com`,
		Created:     time.Date(2025, 5, 5, 0, 0, 0, 0, time.UTC),
		ExpiresAt:   &expires,
	}

	out, err := GenerateKeyContract(cwd, store, meta, trickyOrgName, `802000-1234 "\`, "https://example.com/nycklar")
	if err != nil {
		t.Fatalf("GenerateKeyContract misslyckades med specialtecken: %v", err)
	}
	if _, err := os.Stat(out); err != nil {
		t.Fatalf("kontraktet skapades inte: %v", err)
	}

	// Utan nyckelkatalog ska kontraktet också gå att skapa.
	meta.ShortFP = "EFGH5678"
	if _, err := GenerateKeyContract(cwd, store, meta, "Förening", "1", ""); err != nil {
		t.Fatalf("GenerateKeyContract utan nyckelkatalog: %v", err)
	}

	entries, err := os.ReadDir(filepath.Join(cwd, ".tooling", "mallar"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "kontrakt_") {
			t.Errorf("tillfällig kontraktsfil lämnades kvar: %s", e.Name())
		}
	}
}

func TestKeyContractUsesFullFingerprint(t *testing.T) {
	meta := keys.KeyMeta{
		Fingerprint: "B45B67818018218AC5A689EAA15BE32DEB2C51A0",
		ShortFP:     "EB2C51A0",
	}
	for _, in := range keyContractInputs(meta, "F", "1", "") {
		if in.key == "fingeravtryck" {
			want := "B45B 6781 8018 218A C5A6 89EA A15B E32D EB2C 51A0"
			if in.value != want {
				t.Fatalf("fingeravtryck = %q, vill ha %q", in.value, want)
			}
			return
		}
	}
	t.Fatal("kontraktet saknar fältet fingeravtryck")
}

func TestKeyContractWithoutEmail(t *testing.T) {
	for _, tc := range []struct{ email, want string }{
		{"", "–"},
		{"anna@example.org", "anna@example.org"},
	} {
		found := false
		for _, in := range keyContractInputs(keys.KeyMeta{Email: tc.email}, "F", "1", "") {
			if in.key == "email" {
				found = true
				if in.value != tc.want {
					t.Errorf("email %q gav %q, vill ha %q", tc.email, in.value, tc.want)
				}
			}
		}
		if !found {
			t.Fatal("kontraktet saknar fältet email")
		}
	}
}
