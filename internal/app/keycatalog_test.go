package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Holatae/docctl/internal/keys"
)

// generatePublicKeyFile skapar en nyckel i en separat arbetsyta och skriver
// dess publika del till en fil, som om en annan person hade skickat den.
func generatePublicKeyFile(t *testing.T, name string) (string, keys.KeyMeta) {
	t.Helper()
	other := t.TempDir()
	if _, err := keys.GenerateKey(other, "X", name, "Justerare", "x@example.com", []byte("korrekt häst batteri"), nil); err != nil {
		t.Fatal(err)
	}
	list, err := keys.ListSignerKeys(other, "X")
	if err != nil || len(list) != 1 {
		t.Fatalf("kunde inte lista nyckeln: %v", err)
	}
	pub, err := keys.PublicKeyArmored(list[0].FilePath)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "publik.asc")
	if err := os.WriteFile(path, pub, 0o644); err != nil {
		t.Fatal(err)
	}
	return path, list[0].KeyMeta
}

func TestImportSignerKey(t *testing.T) {
	root, org := setupTestOrg(t)
	path, src := generatePublicKeyFile(t, "Bertil Justerare")

	meta, err := ImportSignerKey(root, org, path)
	if err != nil {
		t.Fatalf("ImportSignerKey: %v", err)
	}
	if meta.Fingerprint != src.Fingerprint || meta.OrgID != org {
		t.Errorf("fel nyckel importerades: %+v", meta)
	}

	var out bytes.Buffer
	if err := ListSignerKeys(root, org, &out); err != nil {
		t.Fatalf("ListSignerKeys: %v", err)
	}
	for _, want := range []string{"Bertil Justerare", "importerad", keys.FormatFingerprint(src.Fingerprint)} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("listan saknar %q:\n%s", want, out.String())
		}
	}
}

func TestImportSignerKey_UnknownOrg(t *testing.T) {
	root, _ := setupTestOrg(t)
	path, _ := generatePublicKeyFile(t, "Bertil")

	if _, err := ImportSignerKey(root, "Okand", path); err == nil || !strings.Contains(err.Error(), "finns inte") {
		t.Fatalf("förväntade fel om okänd förening, fick %v", err)
	}
	if _, err := ImportSignerKey(root, "ogiltig/id", path); err == nil {
		t.Fatal("ogiltigt org-ID godtogs")
	}
}

func TestImportSignerKey_OutsideWorkspace(t *testing.T) {
	path, _ := generatePublicKeyFile(t, "Bertil")
	_, err := ImportSignerKey(t.TempDir(), "TestOrg", path)
	if err == nil || !strings.Contains(err.Error(), "docctl init") {
		t.Fatalf("förväntade fel om saknat arbetsutrymme, fick %v", err)
	}
}

func TestListSignerKeys_Empty(t *testing.T) {
	root, org := setupTestOrg(t)
	var out bytes.Buffer
	if err := ListSignerKeys(root, org, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Inga nycklar") {
		t.Errorf("oväntad utskrift: %q", out.String())
	}
}

func TestExportOwnPublicKey(t *testing.T) {
	root, org := setupTestOrg(t)
	if _, err := keys.GenerateKey(root, org, "Anna Ordförande", "Ordförande", "anna@example.com", []byte("korrekt häst batteri"), nil); err != nil {
		t.Fatal(err)
	}
	list, err := keys.ListSignerKeys(root, org)
	if err != nil || len(list) != 1 {
		t.Fatalf("kunde inte lista nyckeln: %v", err)
	}
	own := list[0]

	var out bytes.Buffer
	if err := ExportOwnPublicKey(root, keys.FormatFingerprint(own.Fingerprint), &out); err != nil {
		t.Fatalf("ExportOwnPublicKey: %v", err)
	}
	if !strings.Contains(out.String(), "BEGIN PGP PUBLIC KEY BLOCK") || strings.Contains(out.String(), "PRIVATE") {
		t.Fatalf("exporten är inte en publik nyckel:\n%s", out.String())
	}

	// Exporten ska gå att importera i en annan arbetsyta.
	other, otherOrg := setupTestOrg(t)
	path := filepath.Join(t.TempDir(), "anna.asc")
	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	meta, err := ImportSignerKey(other, otherOrg, path)
	if err != nil {
		t.Fatalf("exporten kunde inte importeras: %v", err)
	}
	if meta.Fingerprint != own.Fingerprint {
		t.Errorf("fel fingeravtryck efter import: %s", meta.Fingerprint)
	}
}

func TestExportOwnPublicKey_RejectsImportedAndUnknown(t *testing.T) {
	root, org := setupTestOrg(t)
	path, src := generatePublicKeyFile(t, "Bertil")
	if _, err := ImportSignerKey(root, org, path); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := ExportOwnPublicKey(root, src.Fingerprint, &out); err == nil || !strings.Contains(err.Error(), "importerad") {
		t.Fatalf("förväntade fel om importerad nyckel, fick %v", err)
	}
	if err := ExportOwnPublicKey(root, strings.Repeat("A", 40), &out); err == nil || !strings.Contains(err.Error(), "hittar ingen") {
		t.Fatalf("förväntade fel om okänd nyckel, fick %v", err)
	}
	if err := ExportOwnPublicKey(root, src.ShortFP, &out); err == nil {
		t.Fatal("kort fingeravtryck godtogs")
	}
	if out.Len() != 0 {
		t.Error("något skrevs ut trots fel")
	}
}
