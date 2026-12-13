package seal

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// sealedDir skapar och förseglar en mapp med testnyckeln.
func sealedDir(t *testing.T, files map[string]string, opts Options) string {
	t.Helper()
	dir := makeDir(t, files)
	if _, err := Seal(dir, testSigner(t), opts); err != nil {
		t.Fatal(err)
	}
	return dir
}

func testFingerprint(t *testing.T) string {
	t.Helper()
	return testSigner(t).Fingerprint()
}

func mustVerify(t *testing.T, path string, opts VerifyOptions) *Report {
	t.Helper()
	r, err := Verify(path, opts)
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	return r
}

func TestVerifyValidArchive(t *testing.T) {
	dir := sealedDir(t, map[string]string{"protokoll.pdf": "pdf", "bilagor/a.pdf": "a"}, Options{})
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}})
	if !r.OK() {
		t.Fatalf("Ett giltigt arkiv underkändes: %+v", r)
	}
	if !r.SignatureValid || !r.Trusted {
		t.Errorf("SignatureValid=%v Trusted=%v", r.SignatureValid, r.Trusted)
	}
	if r.FilesOK != 3 {
		t.Errorf("FilesOK = %d, förväntade 3 (inklusive %s)", r.FilesOK, PublicKeyName)
	}
	if len(r.Warnings) != 0 {
		t.Errorf("Oväntade varningar: %v", r.Warnings)
	}
	if r.Timestamp != TimestampMissing {
		t.Errorf("Timestamp = %q", r.Timestamp)
	}
	if len(r.SignerIdentities) == 0 || !strings.Contains(r.SignerIdentities[0], "test@test.test") {
		t.Errorf("SignerIdentities = %v", r.SignerIdentities)
	}
}

func TestVerifyWithoutTrustAnchorWarns(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	r := mustVerify(t, dir, VerifyOptions{})
	if !r.OK() {
		t.Fatalf("Arkivet underkändes: %v", r.Problems)
	}
	if r.Trusted {
		t.Error("Signeraren räknades som betrodd utan betrott fingeravtryck")
	}
	if len(r.Warnings) == 0 || !strings.Contains(strings.Join(r.Warnings, "\n"), testFingerprint(t)) {
		t.Errorf("Förväntade en varning med fingeravtrycket, fick %v", r.Warnings)
	}
}

func TestVerifyFingerprintFormats(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	fp := testFingerprint(t)
	var spaced strings.Builder
	for i := 0; i < len(fp); i += 4 {
		spaced.WriteString(strings.ToLower(fp[i:i+4]) + " ")
	}
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{spaced.String()}})
	if !r.OK() || !r.Trusted {
		t.Errorf("Fingeravtryck med mellanslag och gemener godtogs inte: %v", r.Problems)
	}
	if _, err := Verify(dir, VerifyOptions{TrustedFingerprints: []string{fp[len(fp)-8:]}}); err == nil {
		t.Error("Ett kort fingeravtryck godtogs")
	}
}

func TestVerifyUntrustedSigner(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{strings.Repeat("A", 40)}})
	if r.OK() || r.Trusted {
		t.Fatal("Ett arkiv signerat med en obetrodd nyckel godkändes")
	}
}

func TestVerifyDetectsChanges(t *testing.T) {
	dir := sealedDir(t, map[string]string{
		"a.pdf":         "a",
		"b.pdf":         "b",
		"bilagor/c.pdf": "c",
	}, Options{})
	write := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.pdf", "ändrad")
	if err := os.Remove(filepath.Join(dir, "b.pdf")); err != nil {
		t.Fatal(err)
	}
	write("bilagor/extra.pdf", "extra")
	write(tempPrefix+"gömd.pdf", "gömd")
	write("bilagor/.DS_Store", "systemfil ignoreras")

	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}})
	if r.OK() {
		t.Fatal("Ett ändrat arkiv godkändes")
	}
	if !r.SignatureValid {
		t.Error("Signaturen över manifestet borde fortfarande vara giltig")
	}
	if !slices.Equal(r.Modified, []string{"a.pdf"}) {
		t.Errorf("Modified = %v", r.Modified)
	}
	if !slices.Equal(r.Missing, []string{"b.pdf"}) {
		t.Errorf("Missing = %v", r.Missing)
	}
	if want := []string{tempPrefix + "gömd.pdf", "bilagor/extra.pdf"}; !slices.Equal(r.Unexpected, want) {
		t.Errorf("Unexpected = %v, förväntade %v", r.Unexpected, want)
	}
}

func TestVerifyDetectsManifestTampering(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	p := filepath.Join(dir, ManifestName)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Replace(data, []byte("a.pdf"), []byte("b.pdf"), 1)
	if err := os.WriteFile(p, tampered, 0o644); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}})
	if r.OK() || r.SignatureValid {
		t.Fatal("Ett ändrat manifest godkändes")
	}
}

func TestVerifyDetectsCRLFConversion(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	p := filepath.Join(dir, ManifestName)
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, dir, VerifyOptions{})
	if r.OK() || r.SignatureValid {
		t.Fatal("Ett manifest med CRLF godkändes")
	}
}

// TestVerifyDetectsResealWithOtherKey simulerar att någon ändrar arkivet och
// förseglar om det med en egen nyckel. Utan betrodd källa ser arkivet giltigt
// ut, vilket är skälet till att ett fingeravtryck behövs.
func TestVerifyDetectsResealWithOtherKey(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	if err := os.WriteFile(filepath.Join(dir, "a.pdf"), []byte("förfalskad"), 0o644); err != nil {
		t.Fatal(err)
	}
	attacker := newTestEntity(t, time.Now(), 0)
	if _, err := Seal(dir, NewEntitySigner(attacker), Options{Force: true}); err != nil {
		t.Fatal(err)
	}

	r := mustVerify(t, dir, VerifyOptions{})
	if !r.OK() || r.Trusted || len(r.Warnings) == 0 {
		t.Errorf("Utan betrodd källa förväntades giltig men obetrodd signatur med varning, fick %+v", r)
	}
	r = mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}})
	if r.OK() {
		t.Error("Ett omförseglat arkiv godkändes mot det betrodda fingeravtrycket")
	}
	r = mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{loadTestEntity(t)}})
	if r.OK() || r.SignatureValid {
		t.Error("Ett omförseglat arkiv godkändes mot den betrodda nyckelringen")
	}
}

func TestVerifyWithKeyring(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{loadTestEntity(t)}})
	if !r.OK() || !r.Trusted {
		t.Errorf("Arkivet godkändes inte mot nyckelringen: %v", r.Problems)
	}
	if len(r.Warnings) != 0 {
		t.Errorf("Oväntade varningar: %v", r.Warnings)
	}
}

func TestVerifyManifestFingerprintMismatch(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	liar := lyingSigner{testSigner(t), strings.Repeat("B", 40)}
	if _, err := Seal(dir, liar, Options{}); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, dir, VerifyOptions{})
	if r.OK() {
		t.Fatal("Ett manifest som anger fel signerare godkändes")
	}
}

type lyingSigner struct {
	Signer
	fp string
}

func (l lyingSigner) Fingerprint() string { return l.fp }

// timedSigner signerar som om klockan vore at.
type timedSigner struct {
	*EntitySigner
	at time.Time
}

func (s timedSigner) SignDetached(message []byte) ([]byte, error) {
	var b bytes.Buffer
	cfg := &packet.Config{Time: func() time.Time { return s.at }}
	if err := openpgp.ArmoredDetachSign(&b, s.Entity, bytes.NewReader(message), cfg); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func newTestEntity(t *testing.T, created time.Time, lifetime time.Duration) *openpgp.Entity {
	t.Helper()
	cfg := &packet.Config{
		Algorithm:       packet.PubKeyAlgoEdDSA,
		Time:            func() time.Time { return created },
		KeyLifetimeSecs: uint32(lifetime.Seconds()),
	}
	e, err := openpgp.NewEntity("Testperson", "", "person@example.org", cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// TestVerifyExpiredKeyUsesSigningTime kontrollerar att en nyckel som har
// gått ut efter signeringen inte underkänner arkivet, men att en signatur
// gjord efter utgångsdatumet gör det.
func TestVerifyExpiredKeyUsesSigningTime(t *testing.T) {
	now := time.Now()
	key := newTestEntity(t, now.Add(-3*time.Hour), 2*time.Hour) // gick ut för en timme sedan

	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	signedInTime := timedSigner{NewEntitySigner(key), now.Add(-2 * time.Hour)}
	if _, err := Seal(dir, signedInTime, Options{Now: func() time.Time { return signedInTime.at }}); err != nil {
		t.Fatal(err)
	}
	fp := signedInTime.Fingerprint()
	if r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{fp}}); !r.OK() {
		t.Errorf("Arkivet underkändes trots att nyckeln var giltig vid signeringen: %v", r.Problems)
	}

	// go-crypto vägrar signera med en utgången nyckel. Signera därför med en
	// nyckel utan utgångsdatum och ge den sedan ett utgångsdatum som passerats
	// före signeringen, som om en uppdaterad nyckel hade hämtats.
	dir = makeDir(t, map[string]string{"a.pdf": "a"})
	key2 := newTestEntity(t, now.Add(-3*time.Hour), 0)
	signedLate := timedSigner{NewEntitySigner(key2), now.Add(-30 * time.Minute)}
	if _, err := Seal(dir, signedLate, Options{Now: func() time.Time { return signedLate.at }}); err != nil {
		t.Fatal(err)
	}
	lifetime := uint32((2 * time.Hour).Seconds())
	for _, id := range key2.Identities {
		id.SelfSignature.KeyLifetimeSecs = &lifetime
	}
	r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key2}})
	if r.OK() {
		t.Error("En signatur gjord efter att nyckeln gått ut godkändes")
	}
	if !strings.Contains(strings.Join(r.Problems, "\n"), "gått ut") {
		t.Errorf("Förväntade ett fel om utgången nyckel, fick %v", r.Problems)
	}
	if c, _ := r.Check(CheckKey); c.Outcome != OutcomeFailed {
		t.Errorf("en utgången nyckel ska underkänna nyckelkontrollen, fick %+v", c)
	}
}

func TestVerifyRevokedKey(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		reason packet.ReasonForRevocation
		wantOK bool
	}{
		{packet.KeyRetired, true},      // pensionerad efter signeringen: gamla signaturer gäller
		{packet.KeyCompromised, false}, // röjd: inga signaturer gäller
	} {
		key := newTestEntity(t, now.Add(-2*time.Hour), 0)
		dir := makeDir(t, map[string]string{"a.pdf": "a"})
		signer := timedSigner{NewEntitySigner(key), now.Add(-time.Hour)}
		if _, err := Seal(dir, signer, Options{Now: func() time.Time { return signer.at }}); err != nil {
			t.Fatal(err)
		}
		if err := key.RevokeKey(tc.reason, "test", nil); err != nil {
			t.Fatal(err)
		}
		r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key}})
		if r.OK() != tc.wantOK {
			t.Errorf("återkallelse %d: OK = %v, förväntade %v (%v)", tc.reason, r.OK(), tc.wantOK, r.Problems)
		}
	}
}

func TestVerifyLegacyManifest(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a", "bilagor/b.pdf": "b"})
	signer := testSigner(t)
	pub, err := signer.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, PublicKeyName), pub, 0o644); err != nil {
		t.Fatal(err)
	}
	var m strings.Builder
	m.WriteString("# Arkivmanifest\n\n**Förseglat:** 2025-05-05 12:00:00\n\nUndertecknad intygar...\n\n### Arkivinnehåll:\n")
	for _, rel := range []string{PublicKeyName, "a.pdf", "bilagor/b.pdf"} {
		sum, err := HashFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			t.Fatal(err)
		}
		m.WriteString("- `" + rel + "` (SHA-256: `" + sum + "`)\n")
	}
	sig, err := signer.SignDetached([]byte(m.String()))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestName), []byte(m.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, SignatureName), sig, 0o644); err != nil {
		t.Fatal(err)
	}

	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{signer.Fingerprint()}})
	if !r.OK() {
		t.Fatalf("Ett giltigt arkiv i det äldre formatet underkändes: %v", r.Problems)
	}
	if r.FilesOK != 3 || len(r.Warnings) == 0 {
		t.Errorf("FilesOK = %d, Warnings = %v", r.FilesOK, r.Warnings)
	}
}

func TestVerifyZIP(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "arkiv")
	if err := os.MkdirAll(filepath.Join(dir, "bilagor"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, c := range map[string]string{"a.pdf": "a", "bilagor/b.pdf": "b"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	zipPath := filepath.Join(root, "paket.zip")
	if _, err := Seal(dir, testSigner(t), Options{ZIPPath: zipPath}); err != nil {
		t.Fatal(err)
	}
	trusted := VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}}
	if r := mustVerify(t, zipPath, trusted); !r.OK() || r.FilesOK != 3 {
		t.Fatalf("Ett giltigt ZIP-arkiv underkändes: %+v", r)
	}

	// Bygg om ZIP-arkivet med en ändrad fil och en post med osäkert namn.
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		var data bytes.Buffer
		_, _ = data.ReadFrom(rc)
		_ = rc.Close()
		if f.Name == "a.pdf" {
			data.Reset()
			data.WriteString("ändrad")
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data.Bytes())
	}
	_ = zr.Close()
	w, err := zw.Create("../utanför.pdf")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("x"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(root, "ändrad.zip")
	if err := os.WriteFile(bad, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, bad, trusted)
	if r.OK() {
		t.Fatal("Ett ändrat ZIP-arkiv godkändes")
	}
	if !slices.Equal(r.Modified, []string{"a.pdf"}) {
		t.Errorf("Modified = %v", r.Modified)
	}
	if !strings.Contains(strings.Join(r.Problems, "\n"), "utanför.pdf") {
		t.Errorf("Posten med osäkert namn rapporterades inte: %v", r.Problems)
	}
}

func TestVerifyNotSealed(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	if _, err := Verify(dir, VerifyOptions{}); err == nil {
		t.Fatal("Verify godtog en mapp utan manifest")
	}
	if _, err := Verify(filepath.Join(dir, "finns-inte"), VerifyOptions{}); err == nil {
		t.Fatal("Verify godtog en sökväg som inte finns")
	}
}

func TestVerifyTimestampWithoutOTS(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	if err := os.WriteFile(filepath.Join(dir, TimestampName), []byte("ots"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}, OTS: true})
	if !r.OK() {
		t.Fatalf("Arkivet underkändes: %v", r.Problems)
	}
	if r.Timestamp != TimestampNotChecked || len(r.Warnings) == 0 {
		t.Errorf("Timestamp = %q, Warnings = %v", r.Timestamp, r.Warnings)
	}
}

func TestNormalizeFingerprint(t *testing.T) {
	fp := "B45B67818018218AC5A689EAA15BE32DEB2C51A0"
	for _, in := range []string{fp, strings.ToLower(fp), "B45B 6781 8018 218A C5A6  89EA A15B E32D EB2C 51A0", "0x" + fp} {
		got, err := NormalizeFingerprint(in)
		if err != nil || got != fp {
			t.Errorf("NormalizeFingerprint(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "EB2C51A0", "A15BE32DEB2C51A0", fp + "00", strings.Replace(fp, "B", "G", 1)} {
		if _, err := NormalizeFingerprint(bad); err == nil {
			t.Errorf("NormalizeFingerprint(%q) godtogs", bad)
		}
	}
}

func TestReadKeyring(t *testing.T) {
	signer := testSigner(t)
	pub, err := signer.PublicKey()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "nycklar.asc")
	if err := os.WriteFile(p, pub, 0o644); err != nil {
		t.Fatal(err)
	}
	el, err := ReadKeyring(p)
	if err != nil || len(el) != 1 {
		t.Fatalf("ReadKeyring = %v, %v", el, err)
	}

	var bin bytes.Buffer
	if err := loadTestEntity(t).Serialize(&bin); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, bin.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if el, err := ReadKeyring(p); err != nil || len(el) != 1 {
		t.Fatalf("ReadKeyring (binär) = %v, %v", el, err)
	}
}
