package keys_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Holatae/docctl/internal/keys"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

func TestGenerateKey(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("korrekt häst batteri")

	shortFP, err := keys.GenerateKey(dir, "testorg", "Test Signator", "Testroll", "test@example.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey returnerade fel: %v", err)
	}
	if len(shortFP) == 0 {
		t.Fatal("shortFP är tom")
	}

	expected := filepath.Join(dir, "testorg_"+shortFP+".asc")
	if _, err := os.Stat(expected); err != nil {
		t.Fatalf("förväntad nyckelfil saknas: %s", expected)
	}

	revoke := filepath.Join(dir, "testorg_"+shortFP+"_REVOKE.asc")
	if _, err := os.Stat(revoke); err != nil {
		t.Fatalf("förväntad återkallningsfil saknas: %s", revoke)
	}

	// Certifikatet används när nyckeln har förlorats eller röjts och ska
	// därför göra alla nyckelns signaturer ogiltiga.
	f, err := os.Open(revoke)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	block, err := armor.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	p, err := packet.Read(block.Body)
	if err != nil {
		t.Fatal(err)
	}
	sig, ok := p.(*packet.Signature)
	if !ok || sig.SigType != packet.SigTypeKeyRevocation {
		t.Fatalf("återkallningsfilen innehåller inget återkallningscertifikat: %T", p)
	}
	if sig.RevocationReason == nil || *sig.RevocationReason != packet.KeyCompromised {
		t.Errorf("återkallningscertifikatets skäl = %v, förväntade KeyCompromised", sig.RevocationReason)
	}
}

func TestListKeysForOrg(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("korrekt häst batteri")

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
	pin := []byte("korrekt häst batteri")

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
	pin := []byte("rätt lösenfras här")

	shortFP, err := keys.GenerateKey(dir, "myorg", "Sven Svensson", "Ordförande", "sven@test.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	keyPath := filepath.Join(dir, "myorg_"+shortFP+".asc")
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
	pin := []byte("rätt lösenfras här")

	shortFP, err := keys.GenerateKey(dir, "myorg", "Anna Andersson", "Sekreterare", "anna@test.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}

	keyPath := filepath.Join(dir, "myorg_"+shortFP+".asc")
	_, err = keys.LoadAndUnlock(keyPath, []byte("fel-pin"))
	if err == nil {
		t.Fatal("LoadAndUnlock borde misslyckas med fel PIN")
	}
}

func TestKeyMeta_Fields(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("korrekt häst batteri")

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

func TestListKeysForOrg_PrefixCollision(t *testing.T) {
	dir := t.TempDir()
	pin := []byte("korrekt häst batteri")

	fp, err := keys.GenerateKey(dir, "Test", "Alice", "Roll", "a@b.com", pin, nil)
	if err != nil {
		t.Fatalf("GenerateKey Test: %v", err)
	}
	if _, err := keys.GenerateKey(dir, "Test_2", "Bob", "Roll", "b@b.com", pin, nil); err != nil {
		t.Fatalf("GenerateKey Test_2: %v", err)
	}

	metas, err := keys.ListKeysForOrg(dir, "Test")
	if err != nil {
		t.Fatalf("ListKeysForOrg: %v", err)
	}
	if len(metas) != 1 || metas[0].ShortFP != fp {
		t.Fatalf("förväntade bara nyckeln för Test, fick %+v", metas)
	}
}

// TestGenerateKeyWithoutEmail kontrollerar att en nyckel kan skapas utan
// e-post, så att ingen e-postadress följer med de arkiv den signerar.
func TestGenerateKeyWithoutEmail(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct{ label, wantUID string }{
		{"Primär 2026", "Anna Andersson (Primär 2026)"},
		{"", "Anna Andersson"},
	} {
		org := "org" + strings.ReplaceAll(tc.label, " ", "")
		if _, err := keys.GenerateKey(dir, org, "Anna Andersson", tc.label, "", []byte("korrekt häst batteri"), nil); err != nil {
			t.Fatal(err)
		}
		metas, err := keys.ListKeysForOrg(dir, org)
		if err != nil || len(metas) != 1 {
			t.Fatalf("ListKeysForOrg: %v %v", metas, err)
		}
		m := metas[0]
		if m.Email != "" || m.Name != "Anna Andersson" || m.Label != tc.label {
			t.Errorf("fel metadata: %+v", m)
		}
		pub, err := keys.PublicKeyArmored(m.FilePath)
		if err != nil {
			t.Fatal(err)
		}
		el, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(pub))
		if err != nil {
			t.Fatal(err)
		}
		for uid := range el[0].Identities {
			if uid != tc.wantUID {
				t.Errorf("användar-ID = %q, vill ha %q", uid, tc.wantUID)
			}
		}
	}
}
