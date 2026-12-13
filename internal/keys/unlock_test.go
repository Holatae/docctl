package keys

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

func generateTestKey(t *testing.T, pin []byte, expiresAt *time.Time) string {
	t.Helper()
	dir := t.TempDir()
	fp, err := GenerateKey(dir, "org", "Test Testsson", "Ordförande", "test@example.com", pin, expiresAt)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	return filepath.Join(dir, ".keys", "org_"+fp+".asc")
}

func writeArmored(t *testing.T, path, blockType string, serialize func(w io.Writer) error) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w, err := armor.Encode(f, blockType, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := serialize(w); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func readEntity(t *testing.T, path string) *openpgp.Entity {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	es, err := openpgp.ReadArmoredKeyRing(f)
	if err != nil || len(es) != 1 {
		t.Fatalf("kunde inte läsa nyckel: %v", err)
	}
	return es[0]
}

func expectErr(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatalf("förväntade fel som innehåller %q, fick inget fel", want)
	}
	if !strings.Contains(err.Error(), want) {
		t.Fatalf("förväntade fel som innehåller %q, fick %q", want, err.Error())
	}
}

func TestLoadAndUnlock_UnlocksSigningKey(t *testing.T) {
	pin := []byte("korrekt häst batteri")
	path := generateTestKey(t, pin, nil)

	e, err := LoadAndUnlock(path, pin)
	if err != nil {
		t.Fatalf("LoadAndUnlock: %v", err)
	}
	k, ok := e.SigningKey(time.Now())
	if !ok {
		t.Fatal("ingen signeringsnyckel")
	}
	if k.PrivateKey == nil || k.PrivateKey.Encrypted {
		t.Fatal("signeringsnyckeln är inte upplåst")
	}
	for _, sub := range e.Subkeys {
		if sub.PrivateKey != nil && sub.PrivateKey.Encrypted {
			t.Fatal("en undernyckel är fortfarande krypterad")
		}
	}
}

func TestLoadAndUnlock_ExpiredKey(t *testing.T) {
	pin := []byte("korrekt häst batteri")
	expires := time.Now().Add(24 * time.Hour)
	path := generateTestKey(t, pin, &expires)

	if _, err := loadAndUnlockAt(path, pin, time.Now()); err != nil {
		t.Fatalf("nyckeln borde gå att använda före utgångsdatum: %v", err)
	}

	_, err := loadAndUnlockAt(path, pin, time.Now().Add(72*time.Hour))
	expectErr(t, err, "nyckeln gick ut")
}

func TestLoadAndUnlock_RevokedKey(t *testing.T) {
	pin := []byte("korrekt häst batteri")
	e, err := openpgp.NewEntity("Test", "Roll", "t@example.com", &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.RevokeKey(packet.KeyRetired, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := e.EncryptPrivateKeys(pin, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "revoked.asc")
	writeArmored(t, path, "PGP PRIVATE KEY BLOCK", func(w io.Writer) error {
		return e.SerializePrivateWithoutSigning(w, nil)
	})

	_, err = LoadAndUnlock(path, pin)
	expectErr(t, err, "återkallad")
}

func TestLoadAndUnlock_PublicKeyOnly(t *testing.T) {
	pin := []byte("korrekt häst batteri")
	e := readEntity(t, generateTestKey(t, pin, nil))

	path := filepath.Join(t.TempDir(), "public.asc")
	writeArmored(t, path, "PGP PUBLIC KEY BLOCK", func(w io.Writer) error {
		return e.Serialize(w)
	})

	_, err := LoadAndUnlock(path, pin)
	expectErr(t, err, "ingen privat nyckel")
}

func TestLoadAndUnlock_NotAKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "skräp.asc")
	if err := os.WriteFile(path, []byte("inte en nyckel"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadAndUnlock(path, []byte("korrekt häst batteri"))
	expectErr(t, err, "ingen giltig OpenPGP-nyckel")
}

func TestLoadAndUnlock_WrongPassphraseMessage(t *testing.T) {
	path := generateTestKey(t, []byte("korrekt häst batteri"), nil)
	_, err := LoadAndUnlock(path, []byte("654321"))
	expectErr(t, err, "fel lösenfras")
}
