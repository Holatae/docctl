package seal

import (
	"bytes"
	"crypto"
	_ "crypto/sha1" // för att kunna skapa en SHA-1-signatur i testet
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// sealSignedAt förseglar en ny mapp med key, med signaturen daterad at.
func sealSignedAt(t *testing.T, key *openpgp.Entity, at time.Time) string {
	t.Helper()
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	signer := timedSigner{NewEntitySigner(key), at}
	if _, err := Seal(dir, signer, Options{Now: func() time.Time { return at }}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func revokeAt(t *testing.T, key *openpgp.Entity, reason packet.ReasonForRevocation, at time.Time) {
	t.Helper()
	if err := key.RevokeKey(reason, "test", &packet.Config{Time: func() time.Time { return at }}); err != nil {
		t.Fatal(err)
	}
}

func problems(r *Report) string { return strings.Join(r.Problems, "\n") }

// TestVerifyRevocationHardness kontrollerar att bara "superseded" och
// "retired" behandlas som mjuka återkallelser (RFC 9580 avsnitt 5.2.3.31).
// En återkallelse utan skäl eller med "no reason" gör även äldre signaturer
// ogiltiga, så att en stulen nyckel inte kan bakdatera signaturer.
func TestVerifyRevocationHardness(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name     string
		reason   *packet.ReasonForRevocation
		wantOK   bool
		wantText string
	}{
		{"retired", reasonPtr(packet.KeyRetired), true, "återkallades"},
		{"superseded", reasonPtr(packet.KeySuperseded), true, "återkallades"},
		{"no reason", reasonPtr(packet.NoReason), false, "återkallad"},
		{"compromised", reasonPtr(packet.KeyCompromised), false, "återkallad"},
		{"okänt skäl", reasonPtr(packet.ReasonForRevocation(99)), false, "återkallad"},
		{"inget skäl alls", nil, false, "återkallad"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := newTestEntity(t, now.Add(-2*time.Hour), 0)
			dir := sealSignedAt(t, key, now.Add(-time.Hour))
			revokeAt(t, key, packet.NoReason, now.Add(-30*time.Minute))
			key.Revocations[0].RevocationReason = tc.reason

			r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key}})
			if r.OK() != tc.wantOK {
				t.Fatalf("OK = %v, förväntade %v (%v)", r.OK(), tc.wantOK, r.Problems)
			}
			all := problems(r) + strings.Join(r.Warnings, "\n")
			if !strings.Contains(all, tc.wantText) {
				t.Errorf("förväntade %q i problem eller varningar, fick %v / %v", tc.wantText, r.Problems, r.Warnings)
			}
		})
	}
}

func reasonPtr(r packet.ReasonForRevocation) *packet.ReasonForRevocation { return &r }

// TestVerifySoftRevocationBeforeSignature kontrollerar att en mjuk
// återkallelse före signaturen underkänner den.
func TestVerifySoftRevocationBeforeSignature(t *testing.T) {
	now := time.Now()
	key := newTestEntity(t, now.Add(-3*time.Hour), 0)
	dir := sealSignedAt(t, key, now.Add(-time.Hour))
	revokeAt(t, key, packet.KeyRetired, now.Add(-2*time.Hour))

	r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key}})
	if r.OK() {
		t.Fatal("en signatur gjord efter att nyckeln pensionerades godkändes")
	}
}

// TestVerifyRevokedSigningSubkey kontrollerar att en hård återkallelse av
// signeringsundernyckeln underkänner signaturen.
func TestVerifyRevokedSigningSubkey(t *testing.T) {
	now := time.Now()
	key := newTestEntity(t, now.Add(-2*time.Hour), 0)
	cfg := &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA, Time: func() time.Time { return now.Add(-2 * time.Hour) }}
	if err := key.AddSigningSubkey(cfg); err != nil {
		t.Fatal(err)
	}
	dir := sealSignedAt(t, key, now.Add(-time.Hour))

	r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key}})
	if !r.OK() {
		t.Fatalf("signatur med undernyckel underkändes: %v", r.Problems)
	}

	sub := &key.Subkeys[len(key.Subkeys)-1]
	if err := key.RevokeSubkey(sub, packet.NoReason, "", &packet.Config{Time: func() time.Time { return now.Add(-30 * time.Minute) }}); err != nil {
		t.Fatal(err)
	}
	r = mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key}})
	if r.OK() || !strings.Contains(problems(r), "återkallad") {
		t.Fatalf("hårt återkallad undernyckel godkändes: %v", r.Problems)
	}
}

// TestVerifyRejectsWeakHash kontrollerar att en signatur med SHA-1
// underkänns, trots att go-crypto v1 själv godkänner den.
func TestVerifyRejectsWeakHash(t *testing.T) {
	key := newTestEntity(t, time.Now().Add(-time.Hour), 0)
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	signer := hashSigner{NewEntitySigner(key), crypto.SHA1}
	if _, err := Seal(dir, signer, Options{}); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key}})
	if r.OK() || !strings.Contains(problems(r), "SHA-1") {
		t.Fatalf("SHA-1-signatur godkändes: %v", r.Problems)
	}
}

type hashSigner struct {
	*EntitySigner
	hash crypto.Hash
}

func (s hashSigner) SignDetached(message []byte) ([]byte, error) {
	// ArmoredDetachSign vägrar SHA-1, så paketet byggs för hand.
	priv := s.Entity.PrivateKey
	sig := &packet.Signature{
		Version:           4,
		SigType:           packet.SigTypeBinary,
		PubKeyAlgo:        priv.PubKeyAlgo,
		Hash:              s.hash,
		CreationTime:      time.Now(),
		IssuerKeyId:       &priv.KeyId,
		IssuerFingerprint: priv.Fingerprint,
	}
	h, err := sig.PrepareSign(nil)
	if err != nil {
		return nil, err
	}
	h.Write(message)
	noSalt := false
	if err := sig.Sign(h, priv, &packet.Config{NonDeterministicSignaturesViaNotation: &noSalt}); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	w, err := armor.Encode(&b, openpgp.SignatureType, nil)
	if err != nil {
		return nil, err
	}
	if err := sig.Serialize(w); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// TestVerifyRejectsSmallRSAKey kontrollerar att en RSA-nyckel under 2048
// bitar underkänns.
func TestVerifyRejectsSmallRSAKey(t *testing.T) {
	cfg := &packet.Config{Algorithm: packet.PubKeyAlgoRSA, RSABits: 1024, Time: func() time.Time { return time.Now().Add(-time.Hour) }}
	key, err := openpgp.NewEntity("Liten", "", "liten@example.org", cfg)
	if err != nil {
		t.Skipf("go-crypto skapar inte RSA-1024: %v", err)
	}
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	if _, err := Seal(dir, NewEntitySigner(key), Options{}); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key}})
	if r.OK() || !strings.Contains(problems(r), "1024 bitar") {
		t.Fatalf("RSA-1024 godkändes: %v", r.Problems)
	}
}

// TestVerifyRejectsMultipleSignaturePackets kontrollerar att en signaturfil
// med flera paket underkänns. Annars kunde tiden läsas från ett paket och
// signaturen verifieras med ett annat.
func TestVerifyRejectsMultipleSignaturePackets(t *testing.T) {
	now := time.Now()
	key := newTestEntity(t, now.Add(-3*time.Hour), 0)
	other := newTestEntity(t, now.Add(-3*time.Hour), 0)
	dir := sealSignedAt(t, key, now.Add(-time.Hour))

	manifest, err := os.ReadFile(filepath.Join(dir, ManifestName))
	if err != nil {
		t.Fatal(err)
	}
	// Ett paket från en okänd nyckel med en tidigare tid, följt av den
	// riktiga signaturen.
	var body bytes.Buffer
	early := &packet.Config{Time: func() time.Time { return now.Add(-2 * time.Hour) }}
	if err := openpgp.DetachSign(&body, other, bytes.NewReader(manifest), early); err != nil {
		t.Fatal(err)
	}
	if err := openpgp.DetachSign(&body, key, bytes.NewReader(manifest), &packet.Config{Time: func() time.Time { return now.Add(-time.Hour) }}); err != nil {
		t.Fatal(err)
	}
	var armored bytes.Buffer
	w, err := armor.Encode(&armored, openpgp.SignatureType, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(body.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, SignatureName), armored.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key}})
	if r.OK() || !strings.Contains(problems(r), "flera paket") {
		t.Fatalf("signaturfil med två paket godkändes: %v", r.Problems)
	}
}

// TestMultiSignerHardRevocation kontrollerar att samma regler gäller för
// arkiv med flera signerare.
func TestMultiSignerHardRevocation(t *testing.T) {
	people := board(t)
	dir := preparedDir(t, people)
	signAll(t, dir, people)

	keyring := openpgp.EntityList{}
	for _, p := range people {
		keyring = append(keyring, p.entity)
	}
	if r := mustVerify(t, dir, VerifyOptions{Keyring: keyring}); !r.OK() {
		t.Fatalf("komplett arkiv underkändes: %v", r.Problems)
	}

	revokeAt(t, people[1].entity, packet.NoReason, time.Now())
	r := mustVerify(t, dir, VerifyOptions{Keyring: keyring})
	if r.OK() || !strings.Contains(problems(r), "återkallad") {
		t.Fatalf("hårt återkallad signerare godkändes: %v", r.Problems)
	}

	people2 := board(t)
	dir2 := preparedDir(t, people2)
	signAll(t, dir2, people2)
	keyring2 := openpgp.EntityList{}
	for _, p := range people2 {
		keyring2 = append(keyring2, p.entity)
	}
	revokeAt(t, people2[0].entity, packet.KeyRetired, time.Now().Add(time.Minute))
	r = mustVerify(t, dir2, VerifyOptions{Keyring: keyring2})
	if !r.OK() {
		t.Fatalf("mjukt återkallad signerare underkändes: %v", r.Problems)
	}
	if !strings.Contains(strings.Join(r.Warnings, "\n"), "återkallades") {
		t.Errorf("förväntade en varning om återkallelsen, fick %v", r.Warnings)
	}
}
