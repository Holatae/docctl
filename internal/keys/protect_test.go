package keys

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// legacyKey skriver en nyckel med det äldre skyddet (Iterated+Salted S2K
// utan AEAD) som docctl använde före Argon2, skyddad med pin.
func legacyKey(t *testing.T, pin []byte) string {
	t.Helper()
	e, err := openpgp.NewEntity("Gammal Nyckel", "", "", &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.PrivateKey.Encrypt(pin); err != nil {
		t.Fatal(err)
	}
	for _, sub := range e.Subkeys {
		if err := sub.PrivateKey.Encrypt(pin); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "org_GAMMAL.asc")
	writeArmored(t, path, "PGP PRIVATE KEY BLOCK", func(w io.Writer) error {
		return e.SerializePrivateWithoutSigning(w, nil)
	})
	return path
}

func TestGenerateKeyUsesStrongProtection(t *testing.T) {
	path := generateTestKey(t, []byte("korrekt häst batteri"), nil)
	weak, err := HasWeakProtection(path)
	if err != nil {
		t.Fatal(err)
	}
	if weak {
		t.Error("en ny nyckel skyddas inte med Argon2 och AEAD")
	}
	if _, err := LoadAndUnlock(path, []byte("korrekt häst batteri")); err != nil {
		t.Fatalf("den nya nyckeln kunde inte låsas upp: %v", err)
	}
}

func TestGenerateKeyRejectsShortPassphrase(t *testing.T) {
	if _, err := GenerateKey(t.TempDir(), "org", "Namn", "", "", []byte("123456"), nil); err == nil {
		t.Fatal("en lösenfras på 6 tecken godtogs")
	}
}

func TestHasWeakProtectionDetectsLegacyKey(t *testing.T) {
	path := legacyKey(t, []byte("123456"))
	weak, err := HasWeakProtection(path)
	if err != nil {
		t.Fatal(err)
	}
	if !weak {
		t.Error("en nyckel med det äldre skyddet rapporterades som stark")
	}
}

func TestReprotect(t *testing.T) {
	path := legacyKey(t, []byte("123456"))
	before, err := LoadAndUnlock(path, []byte("123456"))
	if err != nil {
		t.Fatal(err)
	}
	newPass := []byte("ny lång lösenfras")

	if err := Reprotect(path, []byte("123456"), newPass); err != nil {
		t.Fatalf("Reprotect: %v", err)
	}
	if weak, err := HasWeakProtection(path); err != nil || weak {
		t.Fatalf("nyckeln skyddas fortfarande svagt (weak=%v, err=%v)", weak, err)
	}
	after, err := LoadAndUnlock(path, newPass)
	if err != nil {
		t.Fatalf("den omkrypterade nyckeln kunde inte låsas upp: %v", err)
	}
	if fullFingerprint(after.PrimaryKey.Fingerprint) != fullFingerprint(before.PrimaryKey.Fingerprint) {
		t.Error("fingeravtrycket ändrades")
	}
	if _, err := LoadAndUnlock(path, []byte("123456")); err == nil {
		t.Error("den gamla PIN-koden fungerar fortfarande")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("nyckelfilen har inte rättigheterna 600: %v %v", info.Mode().Perm(), err)
	}
}

func TestReprotectLeavesFileOnError(t *testing.T) {
	path := legacyKey(t, []byte("123456"))
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Reprotect(path, []byte("fel pin"), []byte("ny lång lösenfras")); err == nil {
		t.Error("fel nuvarande lösenfras godtogs")
	}
	if err := Reprotect(path, []byte("123456"), []byte("kort")); err == nil {
		t.Error("en för kort ny lösenfras godtogs")
	}
	now, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(now) != string(original) {
		t.Error("nyckelfilen ändrades trots att omkrypteringen misslyckades")
	}
}
