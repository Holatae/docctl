package keys

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// publicKeyOf returnerar den publika delen av nyckeln i path, i ASCII-armor.
func publicKeyOf(t *testing.T, path string) []byte {
	t.Helper()
	pub, err := PublicKeyArmored(path)
	if err != nil {
		t.Fatalf("PublicKeyArmored: %v", err)
	}
	return pub
}

func writeTemp(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "nyckel.asc")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportPublicKey_SavesUnderFullFingerprint(t *testing.T) {
	src := generateTestKey(t, []byte("korrekt häst batteri"), nil)
	want := readEntity(t, src)
	root := t.TempDir()

	meta, err := ImportPublicKey(root, "MIFF", writeTemp(t, publicKeyOf(t, src)))
	if err != nil {
		t.Fatalf("ImportPublicKey: %v", err)
	}

	fp := fullFingerprint(want.PrimaryKey.Fingerprint)
	if meta.Fingerprint != fp {
		t.Errorf("Fingerprint = %s, vill ha %s", meta.Fingerprint, fp)
	}
	if meta.OrgID != "MIFF" || meta.Name != "Test Testsson" || meta.Email != "test@example.com" {
		t.Errorf("fel metadata: %+v", meta)
	}
	wantPath := filepath.Join(root, ".keys", "publika", "MIFF_"+fp+".asc")
	if meta.FilePath != wantPath {
		t.Errorf("FilePath = %s, vill ha %s", meta.FilePath, wantPath)
	}

	saved := readEntity(t, wantPath)
	if saved.PrivateKey != nil {
		t.Error("den sparade filen innehåller en privat nyckel")
	}
}

func TestImportPublicKey_SameKeyTwiceGivesOneFile(t *testing.T) {
	src := generateTestKey(t, []byte("korrekt häst batteri"), nil)
	root := t.TempDir()
	path := writeTemp(t, publicKeyOf(t, src))

	for i := 0; i < 2; i++ {
		if _, err := ImportPublicKey(root, "MIFF", path); err != nil {
			t.Fatalf("import %d: %v", i+1, err)
		}
	}
	entries, err := os.ReadDir(PublicKeysDir(root))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("förväntade en fil, fick %d", len(entries))
	}
}

func TestImportPublicKey_AcceptsBinaryKey(t *testing.T) {
	e := readEntity(t, generateTestKey(t, []byte("korrekt häst batteri"), nil))
	var b bytes.Buffer
	if err := e.Serialize(&b); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportPublicKey(t.TempDir(), "MIFF", writeTemp(t, b.Bytes())); err != nil {
		t.Fatalf("binär nyckel avvisades: %v", err)
	}
}

func TestImportPublicKey_RejectsPrivateKey(t *testing.T) {
	src := generateTestKey(t, []byte("korrekt häst batteri"), nil)
	root := t.TempDir()
	_, err := ImportPublicKey(root, "MIFF", src)
	expectErr(t, err, "privat nyckel")
	if _, err := os.Stat(PublicKeysDir(root)); !os.IsNotExist(err) {
		t.Error("katalogen skapades trots att importen avvisades")
	}
}

func TestImportPublicKey_RejectsSeveralKeys(t *testing.T) {
	a := publicKeyOf(t, generateTestKey(t, []byte("korrekt häst batteri"), nil))
	b := publicKeyOf(t, generateTestKey(t, []byte("korrekt häst batteri"), nil))
	_, err := ImportPublicKey(t.TempDir(), "MIFF", writeTemp(t, append(a, b...)))
	expectErr(t, err, "2 nycklar")
}

func TestImportPublicKey_RejectsGarbage(t *testing.T) {
	_, err := ImportPublicKey(t.TempDir(), "MIFF", writeTemp(t, []byte("inte en nyckel")))
	expectErr(t, err, "ingen giltig OpenPGP-nyckel")
}

func TestImportPublicKey_RejectsInvalidOrgID(t *testing.T) {
	path := writeTemp(t, publicKeyOf(t, generateTestKey(t, []byte("korrekt häst batteri"), nil)))
	for _, org := range []string{"", "../x", "a/b", "*"} {
		if _, err := ImportPublicKey(t.TempDir(), org, path); err == nil {
			t.Errorf("org-ID %q godtogs", org)
		}
	}
}

func TestImportPublicKey_RejectsExpiredKey(t *testing.T) {
	expires := time.Now().Add(48 * time.Hour)
	pub := publicKeyOf(t, generateTestKey(t, []byte("korrekt häst batteri"), &expires))
	_, err := importPublicKeyAt(t.TempDir(), "MIFF", pub, time.Now().Add(30*24*time.Hour))
	expectErr(t, err, "gick ut")
}

func TestImportPublicKey_RejectsRevokedKey(t *testing.T) {
	e, err := openpgp.NewEntity("Återkallad", "", "r@example.com", &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.RevokeKey(packet.KeyCompromised, "röjd", nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "revoked.asc")
	writeArmored(t, path, openpgp.PublicKeyType, func(w io.Writer) error { return e.Serialize(w) })

	_, err = ImportPublicKey(t.TempDir(), "MIFF", path)
	expectErr(t, err, "återkallad")
}

func TestListSignerKeys_OwnAndImported(t *testing.T) {
	root := t.TempDir()
	pin := []byte("korrekt häst batteri")

	ownShort, err := GenerateKey(root, "MIFF", "Anna Andersson", "Ordförande", "anna@example.com", pin, nil)
	if err != nil {
		t.Fatal(err)
	}
	ownPath := filepath.Join(root, ".keys", "MIFF_"+ownShort+".asc")

	other := generateTestKey(t, pin, nil)
	if _, err := ImportPublicKey(root, "MIFF", writeTemp(t, publicKeyOf(t, other))); err != nil {
		t.Fatal(err)
	}
	// Den egna nyckeln importeras också. Den ska bara visas en gång.
	if _, err := ImportPublicKey(root, "MIFF", writeTemp(t, publicKeyOf(t, ownPath))); err != nil {
		t.Fatal(err)
	}
	// En nyckel för en förening med liknande ID ska inte komma med.
	if _, err := ImportPublicKey(root, "MIFF_2", writeTemp(t, publicKeyOf(t, generateTestKey(t, pin, nil)))); err != nil {
		t.Fatal(err)
	}

	list, err := ListSignerKeys(root, "MIFF")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("förväntade 2 nycklar, fick %d: %+v", len(list), list)
	}
	if !list[0].Own || list[0].Name != "Anna Andersson" || list[0].FilePath != ownPath {
		t.Errorf("första nyckeln ska vara den egna: %+v", list[0])
	}
	if list[1].Own || list[1].Name != "Test Testsson" {
		t.Errorf("andra nyckeln ska vara den importerade: %+v", list[1])
	}

	all, err := ListSignerKeys(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("förväntade 3 nycklar för alla föreningar, fick %d", len(all))
	}
}

func TestListSignerKeys_EmptyWorkspace(t *testing.T) {
	list, err := ListSignerKeys(t.TempDir(), "MIFF")
	if err != nil {
		t.Fatalf("ListSignerKeys: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("förväntade tom lista, fick %d", len(list))
	}
}

func TestFindSignerKey(t *testing.T) {
	root := t.TempDir()
	src := generateTestKey(t, []byte("korrekt häst batteri"), nil)
	meta, err := ImportPublicKey(root, "MIFF", writeTemp(t, publicKeyOf(t, src)))
	if err != nil {
		t.Fatal(err)
	}

	spaced := strings.ToLower(FormatFingerprint(meta.Fingerprint))
	k, err := FindSignerKey(root, "MIFF", spaced)
	if err != nil {
		t.Fatalf("FindSignerKey med mellanslag och gemener: %v", err)
	}
	if k.Fingerprint != meta.Fingerprint {
		t.Errorf("fel nyckel: %s", k.Fingerprint)
	}

	_, err = FindSignerKey(root, "MIFF", meta.ShortFP)
	expectErr(t, err, "inte ett fullständigt fingeravtryck")

	_, err = FindSignerKey(root, "ANNAN", meta.Fingerprint)
	expectErr(t, err, "hittar ingen nyckel")
}

func TestPublicKeyArmored_StripsPrivateKey(t *testing.T) {
	pub := publicKeyOf(t, generateTestKey(t, []byte("korrekt häst batteri"), nil))
	if !bytes.HasSuffix(pub, []byte("-----\n")) {
		t.Error("exporten slutar inte med en radbrytning")
	}
	if !bytes.Contains(pub, []byte("BEGIN PGP PUBLIC KEY BLOCK")) {
		t.Fatalf("fel armor-typ:\n%s", pub)
	}
	es, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(pub))
	if err != nil || len(es) != 1 {
		t.Fatalf("kunde inte läsa exporten: %v", err)
	}
	if es[0].PrivateKey != nil {
		t.Error("exporten innehåller en privat nyckel")
	}
}

func TestNormalizeFingerprint(t *testing.T) {
	fp := "B45B67818018218AC5A689EAA15BE32DEB2C51A0"
	for _, in := range []string{fp, strings.ToLower(fp), FormatFingerprint(fp), "B4:5B:67:81:80:18:21:8A:C5:A6:89:EA:A1:5B:E3:2D:EB:2C:51:A0"} {
		got, err := NormalizeFingerprint(in)
		if err != nil || got != fp {
			t.Errorf("NormalizeFingerprint(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "EB2C51A0", fp + "00", strings.Replace(fp, "B", "X", 1)} {
		if _, err := NormalizeFingerprint(in); err == nil {
			t.Errorf("NormalizeFingerprint(%q) godtogs", in)
		}
	}
}
