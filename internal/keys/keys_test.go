package keys_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"docctl/internal/keys"
)

func TestGenerateKey(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("test-pin-123")

	shortFP, err := keys.GenerateKey(dir, "testorg", "Test Signator", "Testroll", "test@example.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey returnerade fel: %v", err)
	}
	if len(shortFP) == 0 {
		t.Fatal("shortFP är tom")
	}

	expected := filepath.Join(dir, ".keys", "testorg_"+shortFP+".asc")
	if _, err := os.Stat(expected); err != nil {
		t.Fatalf("förväntad nyckelfil saknas: %s", expected)
	}

	revoke := filepath.Join(dir, ".keys", "testorg_"+shortFP+"_REVOKE.asc")
	if _, err := os.Stat(revoke); err != nil {
		t.Fatalf("förväntad återkallningsfil saknas: %s", revoke)
	}
}

func TestListKeysForOrg(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("pin")

	fp1, err := keys.GenerateKey(dir, "org1", "Alice", "Roll", "a@b.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey org1: %v", err)
	}
	_, err = keys.GenerateKey(dir, "org2", "Bob", "Roll", "b@b.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey org2: %v", err)
	}

	metas, err := keys.ListKeysForOrg(dir, "org1")
	if err != nil {
		t.Fatalf("ListKeysForOrg: %v", err)
	}
	if len(metas) != 1 {
		t.Fatalf("förväntade 1 nyckel för org1, fick %d", len(metas))
	}
	if metas[0].ShortFP != fp1 {
		t.Errorf("ShortFP mismatch: fick %s, vill ha %s", metas[0].ShortFP, fp1)
	}
	if metas[0].OrgID != "org1" {
		t.Errorf("OrgID mismatch: %s", metas[0].OrgID)
	}
}

func TestListAllKeys(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("pin")

	for _, org := range []string{"a", "b", "c"} {
		if _, err := keys.GenerateKey(dir, org, "Namn", "Roll", org+"@test.com", pin, nil); err != nil {
			t.Fatalf("GenerateKey %s: %v", org, err)
		}
	}

	metas, err := keys.ListAllKeys(dir)
	if err != nil {
		t.Fatalf("ListAllKeys: %v", err)
	}
	if len(metas) != 3 {
		t.Fatalf("förväntade 3 nycklar, fick %d", len(metas))
	}
}

func TestLoadAndUnlock_CorrectPin(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("rätt-pin")

	shortFP, err := keys.GenerateKey(dir, "myorg", "Sven Svensson", "Ordförande", "sven@test.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	keyPath := filepath.Join(dir, ".keys", "myorg_"+shortFP+".asc")
	entity, err := keys.LoadAndUnlock(keyPath, pin)
	if err != nil {
		t.Fatalf("LoadAndUnlock med rätt PIN misslyckades: %v", err)
	}
	if entity == nil {
		t.Fatal("entity är nil")
	}
	if entity.PrivateKey == nil {
		t.Fatal("PrivateKey är nil")
	}
	if entity.PrivateKey.Encrypted {
		t.Fatal("nyckeln är fortfarande krypterad efter upplåsning")
	}
}

func TestLoadAndUnlock_WrongPin(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("rätt-pin")

	shortFP, err := keys.GenerateKey(dir, "myorg", "Anna Andersson", "Sekreterare", "anna@test.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	keyPath := filepath.Join(dir, ".keys", "myorg_"+shortFP+".asc")
	_, err = keys.LoadAndUnlock(keyPath, []byte("fel-pin"))
	if err == nil {
		t.Fatal("LoadAndUnlock borde misslyckas med fel PIN")
	}
}

func TestKeyMeta_Fields(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("pin")

	_, err := keys.GenerateKey(dir, "testorg", "Karl Karlsson", "Kassör", "karl@test.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	metas, err := keys.ListKeysForOrg(dir, "testorg")
	if err != nil || len(metas) == 0 {
		t.Fatalf("ListKeysForOrg: %v (antal: %d)", err, len(metas))
	}

	m := metas[0]
	if m.Name != "Karl Karlsson" {
		t.Errorf("Name: fick %q", m.Name)
	}
	if m.Email != "karl@test.com" {
		t.Errorf("Email: fick %q", m.Email)
	}
	if m.Label != "Kassör" {
		t.Errorf("Label: fick %q", m.Label)
	}
	if m.Created.IsZero() {
		t.Error("Created är noll")
	}
}

func TestFormatFingerprint(t *testing.T) {
	cases := map[string]string{
		"B45B67818018218AC5A689EAA15BE32DEB2C51A0": "B45B 6781 8018 218A C5A6 89EA A15B E32D EB2C 51A0",
		"ABCDEF":   "ABCD EF",
		"":         "",
		"ABCD1234": "ABCD 1234",
	}
	for in, want := range cases {
		if got := keys.FormatFingerprint(in); got != want {
			t.Errorf("FormatFingerprint(%q) = %q, vill ha %q", in, got, want)
		}
	}
}

func TestKeyMeta_FullFingerprint(t *testing.T) {
	dir := t.TempDir()
	shortFP, err := keys.GenerateKey(dir, "org", "Namn", "Roll", "n@test.com", []byte("pin"), nil)
	if err != nil {
		t.Fatal(err)
	}
	metas, err := keys.ListKeysForOrg(dir, "org")
	if err != nil || len(metas) != 1 {
		t.Fatalf("ListKeysForOrg: %v (antal %d)", err, len(metas))
	}
	fp := metas[0].Fingerprint
	if len(fp) != 40 {
		t.Fatalf("Fingerprint ska ha 40 hex-tecken, fick %d: %q", len(fp), fp)
	}
	if !strings.HasSuffix(fp, shortFP) || metas[0].ShortFP != shortFP {
		t.Errorf("ShortFP %q ska vara slutet av Fingerprint %q", shortFP, fp)
	}
	if strings.ToUpper(fp) != fp {
		t.Errorf("Fingerprint ska vara versaler: %q", fp)
	}
}
