package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Holatae/docctl/internal/assets"
)

func TestValidateOrgID(t *testing.T) {
	for _, ok := range []string{"SVDK", "miff", "Org-2", "a1"} {
		if err := ValidateOrgID(ok); err != nil {
			t.Errorf("ValidateOrgID(%q) borde godkännas: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "../ut", "a/b", "Mitt org", "Test_2", "Å", ".", "x\n"} {
		if err := ValidateOrgID(bad); err == nil {
			t.Errorf("ValidateOrgID(%q) borde avvisas", bad)
		}
	}
}

func TestValidateDate(t *testing.T) {
	for _, ok := range []string{"2025-05-05", "2024-02-29"} {
		if err := ValidateDate(ok); err != nil {
			t.Errorf("ValidateDate(%q) borde godkännas: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "2025", "abcd-xx", "2025-13-01", "2025-02-30", "2025-5-5", "2025-05-05/../x"} {
		if err := ValidateDate(bad); err == nil {
			t.Errorf("ValidateDate(%q) borde avvisas", bad)
		}
	}
}

func TestValidateName(t *testing.T) {
	for _, ok := range []string{"styrelsen", "årsmöte", "IT-policy", "Motion angående (x)", "Policy 2.0"} {
		if err := ValidateName(ok, "namnet"); err != nil {
			t.Errorf("ValidateName(%q) borde godkännas: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "   ", ".", "..", "../ut", "a/b", `a\b`, "a..b", ".dold", "slut.",
		" inledande", "avslutande ", "rad\nbrytning", "tab\t", "a:b", "a*b", "a?b", `a"b`, "a<b", "a|b",
	} {
		if err := ValidateName(bad, "namnet"); err == nil {
			t.Errorf("ValidateName(%q) borde avvisas", bad)
		}
	}
}

func TestCreateOrganizationRejectsInvalidID(t *testing.T) {
	cwd := t.TempDir()
	if err := FirstTimeRun(filepath.Join(cwd, ".tooling"), cwd, assets.Files); err != nil {
		t.Fatal(err)
	}
	if err := CreateOrganization(cwd, "../ut", "X", "1"); err == nil {
		t.Fatal("CreateOrganization accepterade org-ID med ../")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(cwd), "ut")); !os.IsNotExist(err) {
		t.Fatal("CreateOrganization skapade en mapp utanför arbetsutrymmet")
	}
	cfg, err := LoadConfig(cwd)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Foreningar["../ut"]; ok {
		t.Fatal("ogiltigt org-ID sparades i konfigurationen")
	}
	if err := CreateOrganization(cwd, "OK", "", "1"); err == nil {
		t.Fatal("CreateOrganization accepterade ett tomt namn")
	}
}

func TestCreateProtokollRejectsInvalidInput(t *testing.T) {
	cwd, id := setupTestOrg(t)
	cases := []struct{ body, date string }{
		{"styrelsen", "2025"},
		{"styrelsen", "abcd-xx"},
		{"../styrelsen", "2025-05-05"},
		{"a/b", "2025-05-05"},
		{"", "2025-05-05"},
	}
	for _, c := range cases {
		if err := CreateProtokoll(cwd, id, c.body, c.date); err == nil {
			t.Errorf("CreateProtokoll(%q, %q) borde avvisas", c.body, c.date)
		}
	}
	cfg, err := LoadConfig(cwd)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range cfg.Foreningar[id].Body {
		if b != "styrelsen" && b != "årsmöte" {
			t.Errorf("ogiltigt organ %q sparades i konfigurationen", b)
		}
	}
}

func TestCreateGoverningDocumentsRejectInvalidNames(t *testing.T) {
	cwd, id := setupTestOrg(t)
	if err := CreateGuidanceDocuments(cwd, id, "../Policy", "IT-policy"); err == nil {
		t.Error("CreateGuidanceDocuments accepterade kategori med ../")
	}
	if err := CreateOtherGoverningDocuments(cwd, id, "Avtal", "../../ut"); err == nil {
		t.Error("CreateOtherGoverningDocuments accepterade dokumentnamn med ../")
	}
	if err := CreateGuidanceDocuments(cwd, id, "Policy", "IT policy"); err != nil {
		t.Errorf("giltigt styrdokument avvisades: %v", err)
	}
}

func TestCreateFODTDocumentRejectsInvalidName(t *testing.T) {
	dir := t.TempDir()
	if err := CreateFODTDocument(dir, "../ut", "__blank__", assets.Files); err == nil {
		t.Error("CreateFODTDocument accepterade dokumentnamn med ../")
	}
}
