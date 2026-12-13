package seal

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// person är en signerare i testerna.
type person struct {
	entity *openpgp.Entity
	role   string
}

// keyCreated är skapandetiden för testpersonernas nycklar. Den ligger före
// de fasta tiderna i testerna, så att resultatet inte beror på dagens datum.
var keyCreated = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func newPerson(t *testing.T, name, role string) person {
	t.Helper()
	e, err := openpgp.NewEntity(name, "", strings.ToLower(strings.Fields(name)[0])+"@example.org",
		&packet.Config{Algorithm: packet.PubKeyAlgoEdDSA, Time: func() time.Time { return keyCreated }})
	if err != nil {
		t.Fatal(err)
	}
	return person{entity: e, role: role}
}

func (p person) fp() string        { return fingerprintOf(p.entity) }
func (p person) signer() Signer    { return NewEntitySigner(p.entity) }
func (p person) name() string      { return p.entity.PrimaryIdentity().UserId.Name }
func (p person) publicKey() []byte { return mustArmor(p.entity) }

func mustArmor(e *openpgp.Entity) []byte {
	pub, err := armorPublicKey(e)
	if err != nil {
		panic(err)
	}
	return pub
}

func (p person) spec() SignerSpec {
	return SignerSpec{Role: p.role, PublicKey: p.publicKey()}
}

// board returnerar en mötesordförande, en sekreterare och en justerare.
func board(t *testing.T) []person {
	t.Helper()
	return []person{
		newPerson(t, "Anna Andersson", "Mötesordförande"),
		newPerson(t, "Bertil Berg", "Mötessekreterare"),
		newPerson(t, "Cecilia Carlsson", "Justerare"),
	}
}

func specs(people []person) []SignerSpec {
	var out []SignerSpec
	for _, p := range people {
		out = append(out, p.spec())
	}
	return out
}

func fps(people []person) []string {
	var out []string
	for _, p := range people {
		out = append(out, p.fp())
	}
	return out
}

func meetingFiles() map[string]string {
	return map[string]string{
		"protokoll.pdf":       "pdf-innehåll",
		"protokoll.html":      "<p>html</p>",
		"bilagor/budget.pdf":  "budget",
		"bilagor/keys/x.txt":  "en vanlig fil i en undermapp som heter keys",
		"signatures-info.txt": "en vanlig fil i roten",
	}
}

// preparedDir förbereder en mapp med mötesfilerna för people.
func preparedDir(t *testing.T, people []person) string {
	t.Helper()
	dir := makeDir(t, meetingFiles())
	if _, err := Prepare(dir, specs(people), PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	return dir
}

func signAll(t *testing.T, dir string, people []person) {
	t.Helper()
	for _, p := range people {
		if _, err := Sign(dir, p.signer(), SignOptions{}); err != nil {
			t.Fatalf("Sign (%s): %v", p.name(), err)
		}
	}
}

func TestPrepareWritesMultiSignerManifest(t *testing.T) {
	people := board(t)
	dir := makeDir(t, meetingFiles())
	at := time.Date(2026, 12, 3, 18, 30, 0, 0, time.FixedZone("CET", 3600))

	res, err := Prepare(dir, specs(people), PrepareOptions{
		Now:       func() time.Time { return at },
		Generator: "docctl test",
		Metadata:  []MetadataField{{"organization", "Miljöföreningen"}},
	})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}

	m, err := ParseManifest([]byte(readManifest(t, dir)))
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if m.FormatVersion != FormatVersionMultiSigner {
		t.Errorf("FormatVersion = %d", m.FormatVersion)
	}
	if !m.PreparedAt.Equal(at) || !res.PreparedAt.Equal(at) {
		t.Errorf("PreparedAt = %v", m.PreparedAt)
	}
	if m.SignerFingerprint != "" || !m.SealedAt.IsZero() {
		t.Error("v2-manifestet har fält från version 1")
	}
	if m.Metadata["organization"] != "Miljöföreningen" || m.Generator != "docctl test" {
		t.Errorf("fel metadata: %v", m.Metadata)
	}
	if len(m.Signers) != 3 {
		t.Fatalf("förväntade 3 signerare, fick %d", len(m.Signers))
	}
	for i, p := range people {
		want := SignerEntry{Fingerprint: p.fp(), Role: p.role, Name: p.name()}
		if m.Signers[i] != want {
			t.Errorf("signerare %d = %+v, vill ha %+v", i, m.Signers[i], want)
		}
	}

	var paths []string
	for _, f := range m.Files {
		paths = append(paths, f.Path)
	}
	for _, p := range people {
		if !slices.Contains(paths, KeyPath(p.fp())) {
			t.Errorf("manifestet saknar %s", KeyPath(p.fp()))
		}
		key, err := os.ReadFile(filepath.Join(dir, KeysDir, p.fp()+".asc"))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(key, []byte("PRIVATE")) {
			t.Error("nyckelfilen innehåller en privat nyckel")
		}
	}
	for _, want := range []string{"bilagor/keys/x.txt", "signatures-info.txt", "protokoll.pdf"} {
		if !slices.Contains(paths, want) {
			t.Errorf("manifestet saknar %s", want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, SignaturesDir)); !os.IsNotExist(err) {
		t.Error("signatures/ ska inte finnas förrän någon har signerat")
	}
	if !strings.Contains(readManifest(t, dir), "Undertecknade intygar") {
		t.Error("manifestet saknar intygandet i plural")
	}
	assertNoTempFiles(t, dir)
}

func TestPrepareNormalizesRoleAndName(t *testing.T) {
	p := newPerson(t, "Anna Andersson", "")
	dir := makeDir(t, meetingFiles())
	_, err := Prepare(dir, []SignerSpec{{Role: " Mötes\nordförande  ", Name: "Anna   \"Ankan\"\tAndersson", PublicKey: p.publicKey()}}, PrepareOptions{})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	m, err := ParseManifest([]byte(readManifest(t, dir)))
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Signers[0]; got.Role != "Mötes ordförande" || got.Name != `Anna "Ankan" Andersson` {
		t.Errorf("fel normalisering: %+v", got)
	}
}

func TestPrepareStripsPrivateKey(t *testing.T) {
	p := newPerson(t, "Anna Andersson", "Ordförande")
	var priv bytes.Buffer
	if err := p.entity.SerializePrivate(&priv, nil); err != nil {
		t.Fatal(err)
	}
	dir := makeDir(t, meetingFiles())
	if _, err := Prepare(dir, []SignerSpec{{Role: "Ordförande", PublicKey: priv.Bytes()}}, PrepareOptions{}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	key, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(KeyPath(p.fp()))))
	if err != nil {
		t.Fatal(err)
	}
	e, err := readSingleKey(key)
	if err != nil {
		t.Fatal(err)
	}
	if e.PrivateKey != nil {
		t.Error("den privata nyckeln hamnade i arkivet")
	}
}

func TestPrepareRejectsInvalidSigners(t *testing.T) {
	a := newPerson(t, "Anna Andersson", "Ordförande")
	b := newPerson(t, "Bertil Berg", "Justerare")

	expired := newTestEntity(t, time.Now().Add(-48*time.Hour), 24*time.Hour)
	revoked := newPerson(t, "Rolf Röjd", "Justerare")
	if err := revoked.entity.RevokeKey(packet.KeyCompromised, "röjd", nil); err != nil {
		t.Fatal(err)
	}

	cases := map[string]struct {
		signers []SignerSpec
		want    string
	}{
		"inga signerare":    {nil, "minst en signerare"},
		"tom roll":          {[]SignerSpec{{Role: "  ", PublicKey: a.publicKey()}}, "rollen saknas"},
		"samma nyckel":      {[]SignerSpec{a.spec(), {Role: "Justerare", PublicKey: a.publicKey()}}, "flera gånger"},
		"två nycklar":       {[]SignerSpec{{Role: "X", PublicKey: append(a.publicKey(), b.publicKey()...)}}, "hittade 2"},
		"skräp":             {[]SignerSpec{{Role: "X", PublicKey: []byte("inte en nyckel")}}, "OpenPGP"},
		"utgången nyckel":   {[]SignerSpec{{Role: "X", PublicKey: mustArmor(expired)}}, "gick ut"},
		"återkallad nyckel": {[]SignerSpec{revoked.spec()}, "återkallad"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := makeDir(t, meetingFiles())
			_, err := Prepare(dir, tc.signers, PrepareOptions{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("förväntade fel med %q, fick %v", tc.want, err)
			}
			if _, err := os.Stat(filepath.Join(dir, ManifestName)); !os.IsNotExist(err) {
				t.Error("manifestet skrevs trots fel")
			}
			if _, err := os.Stat(filepath.Join(dir, KeysDir)); !os.IsNotExist(err) {
				t.Error("keys/ skrevs trots fel")
			}
			assertNoTempFiles(t, dir)
		})
	}
}

func TestPrepareRejectsEmptyDir(t *testing.T) {
	dir := makeDir(t, nil)
	if _, err := Prepare(dir, specs(board(t)), PrepareOptions{}); !errors.Is(err, ErrEmpty) {
		t.Fatalf("förväntade ErrEmpty, fick %v", err)
	}
}

func TestPrepareRequiresForce(t *testing.T) {
	people := board(t)

	t.Run("redan förberett", func(t *testing.T) {
		dir := preparedDir(t, people)
		if _, err := Prepare(dir, specs(people), PrepareOptions{}); !errors.Is(err, ErrAlreadyPrepared) {
			t.Fatalf("förväntade ErrAlreadyPrepared, fick %v", err)
		}
	})

	t.Run("förseglat med version 1", func(t *testing.T) {
		dir := sealedDir(t, meetingFiles(), Options{})
		if _, err := Prepare(dir, specs(people), PrepareOptions{}); !errors.Is(err, ErrAlreadyPrepared) {
			t.Fatalf("förväntade ErrAlreadyPrepared, fick %v", err)
		}
		if _, err := Prepare(dir, specs(people), PrepareOptions{Force: true}); err != nil {
			t.Fatalf("Prepare med Force: %v", err)
		}
		for _, name := range []string{SignatureName, PublicKeyName} {
			if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
				t.Errorf("%s från förseglingen finns kvar", name)
			}
		}
		signAll(t, dir, people)
		if r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: fps(people)}); !r.OK() {
			t.Fatalf("arkivet godkändes inte: %v", r.Problems)
		}
	})

	t.Run("omförberedelse tar bort signaturer", func(t *testing.T) {
		dir := preparedDir(t, people)
		signAll(t, dir, people[:2])
		newBoard := []person{people[0], newPerson(t, "David Dahl", "Justerare")}
		if _, err := Prepare(dir, specs(newBoard), PrepareOptions{Force: true}); err != nil {
			t.Fatalf("Prepare med Force: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, SignaturesDir)); !os.IsNotExist(err) {
			t.Error("gamla signaturer finns kvar")
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(KeyPath(people[1].fp())))); !os.IsNotExist(err) {
			t.Error("en gammal signerares nyckel finns kvar")
		}
		st, err := ReadStatus(dir)
		if err != nil {
			t.Fatal(err)
		}
		if st.SignedCount() != 0 || len(st.Signers) != 2 {
			t.Errorf("fel status efter omförberedelse: %+v", st.Signers)
		}
	})
}

func TestSignAndVerifyFullFlow(t *testing.T) {
	people := board(t)
	dir := preparedDir(t, people)
	zipPath := filepath.Join(t.TempDir(), "Arkivpaket.zip")

	for i, p := range people {
		res, err := Sign(dir, p.signer(), SignOptions{ZIPPath: zipPath})
		if err != nil {
			t.Fatalf("Sign (%s): %v", p.name(), err)
		}
		if res.Signer.Fingerprint != p.fp() || res.Signer.Role != p.role {
			t.Errorf("fel signerare i resultatet: %+v", res.Signer)
		}
		if got := res.Status.SignedCount(); got != i+1 {
			t.Errorf("efter %d signaturer visar status %d", i+1, got)
		}
		last := i == len(people)-1
		if res.Status.Complete() != last {
			t.Errorf("Complete() = %v efter %d signaturer", res.Status.Complete(), i+1)
		}
		_, statErr := os.Stat(zipPath)
		if last != (statErr == nil) || (last && res.ZIPPath != zipPath) {
			t.Errorf("ZIP ska skapas först när alla har signerat (signatur %d, finns: %v)", i+1, statErr == nil)
		}
		if !last {
			r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: fps(people)})
			if r.OK() {
				t.Errorf("ett ofullständigt arkiv godkändes efter %d signaturer", i+1)
			}
		}
	}

	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: fps(people)})
	if !r.OK() {
		t.Fatalf("arkivet godkändes inte: problem %v, ändrade %v, saknade %v, okända %v", r.Problems, r.Modified, r.Missing, r.Unexpected)
	}
	if len(r.Signers) != 3 {
		t.Fatalf("förväntade 3 signerare i rapporten, fick %d", len(r.Signers))
	}
	for i, s := range r.Signers {
		if s.State != SignerSigned || !s.Trusted || s.SignedAt.IsZero() || len(s.Identities) == 0 {
			t.Errorf("signerare %d: %+v", i, s)
		}
	}
	if r.SignerFingerprint != "" {
		t.Error("SignerFingerprint ska vara tomt för flera signerare")
	}
	if r.Timestamp != TimestampMissing {
		t.Errorf("Timestamp = %s", r.Timestamp)
	}

	zr := mustVerify(t, zipPath, VerifyOptions{TrustedFingerprints: fps(people)})
	if !zr.OK() {
		t.Fatalf("ZIP-arkivet godkändes inte: %v %v %v %v", zr.Problems, zr.Modified, zr.Missing, zr.Unexpected)
	}
	names := zipNames(t, zipPath)
	for _, p := range people {
		for _, want := range []string{SignaturePath(p.fp()), KeyPath(p.fp())} {
			if !slices.Contains(names, want) {
				t.Errorf("ZIP saknar %s", want)
			}
		}
	}
	assertNoTempFiles(t, dir)
}

func TestVerifyMultiSignerTrust(t *testing.T) {
	people := board(t)
	dir := preparedDir(t, people)
	signAll(t, dir, people)

	t.Run("utan betrodda nycklar", func(t *testing.T) {
		r := mustVerify(t, dir, VerifyOptions{})
		if !r.OK() {
			t.Fatalf("arkivet godkändes inte: %v", r.Problems)
		}
		if len(r.Warnings) == 0 || !strings.Contains(strings.Join(r.Warnings, "\n"), "bevisar vem som signerade") {
			t.Errorf("förväntade en varning om förtroende: %v", r.Warnings)
		}
		for _, s := range r.Signers {
			if s.Trusted {
				t.Error("en signerare markerades som betrodd utan betrodda nycklar")
			}
		}
	})

	t.Run("en signerare är inte betrodd", func(t *testing.T) {
		r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: fps(people)[:2]})
		if r.OK() {
			t.Fatal("arkivet godkändes trots att en signerare inte är betrodd")
		}
		if !strings.Contains(strings.Join(r.Problems, "\n"), people[2].name()) {
			t.Errorf("problemet nämner inte signeraren: %v", r.Problems)
		}
	})

	t.Run("nyckelring med flera armor-block", func(t *testing.T) {
		var ring []byte
		for _, p := range people {
			ring = append(ring, p.publicKey()...)
		}
		path := filepath.Join(t.TempDir(), "ring.asc")
		if err := os.WriteFile(path, ring, 0o644); err != nil {
			t.Fatal(err)
		}
		kr, err := ReadKeyring(path)
		if err != nil {
			t.Fatal(err)
		}
		if len(kr) != 3 {
			t.Fatalf("ReadKeyring läste %d nycklar, förväntade 3", len(kr))
		}
		r := mustVerify(t, dir, VerifyOptions{Keyring: kr})
		if !r.OK() {
			t.Fatalf("arkivet godkändes inte: %v", r.Problems)
		}
		for _, s := range r.Signers {
			if !s.Trusted {
				t.Errorf("%s är inte betrodd", s.Name)
			}
		}
	})

	t.Run("nyckelringen saknar en signerare", func(t *testing.T) {
		r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{people[0].entity, people[1].entity}})
		if r.OK() {
			t.Fatal("arkivet godkändes trots att en signerares nyckel saknas i nyckelringen")
		}
	})
}

func TestVerifyMultiSignerDetectsTampering(t *testing.T) {
	people := board(t)
	trusted := VerifyOptions{TrustedFingerprints: fps(people)}

	cases := map[string]struct {
		tamper func(t *testing.T, dir string)
		check  func(t *testing.T, r *Report)
	}{
		"saknad signatur": {
			func(t *testing.T, dir string) {
				_ = os.Remove(filepath.Join(dir, filepath.FromSlash(SignaturePath(people[1].fp()))))
			},
			func(t *testing.T, r *Report) {
				if r.Signers[1].State != SignerPending {
					t.Errorf("State = %s", r.Signers[1].State)
				}
			},
		},
		"ändrad fil": {
			func(t *testing.T, dir string) {
				_ = os.WriteFile(filepath.Join(dir, "protokoll.pdf"), []byte("ändrad"), 0o644)
			},
			func(t *testing.T, r *Report) {
				if !slices.Contains(r.Modified, "protokoll.pdf") {
					t.Errorf("Modified = %v", r.Modified)
				}
			},
		},
		"utbytt nyckel": {
			func(t *testing.T, dir string) {
				other := newPerson(t, "Mallory", "X")
				_ = os.WriteFile(filepath.Join(dir, filepath.FromSlash(KeyPath(people[0].fp()))), other.publicKey(), 0o644)
			},
			func(t *testing.T, r *Report) {
				if !slices.Contains(r.Modified, KeyPath(people[0].fp())) {
					t.Errorf("Modified = %v", r.Modified)
				}
			},
		},
		"ändrat manifest": {
			func(t *testing.T, dir string) {
				p := filepath.Join(dir, ManifestName)
				data, _ := os.ReadFile(p)
				_ = os.WriteFile(p, bytes.Replace(data, []byte("Justerare"), []byte("Ordförande"), 1), 0o644)
			},
			func(t *testing.T, r *Report) {
				for _, s := range r.Signers {
					if s.State != SignerInvalid {
						t.Errorf("%s: State = %s", s.Name, s.State)
					}
				}
			},
		},
		"utbytt signatur": {
			func(t *testing.T, dir string) {
				sig, _ := os.ReadFile(filepath.Join(dir, filepath.FromSlash(SignaturePath(people[0].fp()))))
				_ = os.WriteFile(filepath.Join(dir, filepath.FromSlash(SignaturePath(people[1].fp()))), sig, 0o644)
			},
			func(t *testing.T, r *Report) {
				if r.Signers[1].State != SignerInvalid {
					t.Errorf("State = %s", r.Signers[1].State)
				}
			},
		},
		"signatur från någon som inte står i listan": {
			func(t *testing.T, dir string) {
				other := newPerson(t, "Mallory", "X")
				sig, _ := other.signer().SignDetached([]byte(readManifest(t, dir)))
				_ = os.WriteFile(filepath.Join(dir, filepath.FromSlash(SignaturePath(other.fp()))), sig, 0o644)
			},
			func(t *testing.T, r *Report) {
				if len(r.Unexpected) != 1 || !strings.HasPrefix(r.Unexpected[0], SignaturesDir+"/") {
					t.Errorf("Unexpected = %v", r.Unexpected)
				}
			},
		},
		"tillagd fil": {
			func(t *testing.T, dir string) {
				_ = os.WriteFile(filepath.Join(dir, "extra.pdf"), []byte("x"), 0o644)
			},
			func(t *testing.T, r *Report) {
				if !slices.Contains(r.Unexpected, "extra.pdf") {
					t.Errorf("Unexpected = %v", r.Unexpected)
				}
			},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := preparedDir(t, people)
			signAll(t, dir, people)
			tc.tamper(t, dir)
			r := mustVerify(t, dir, trusted)
			if r.OK() {
				t.Fatal("ett manipulerat arkiv godkändes")
			}
			tc.check(t, r)
		})
	}
}

func TestVerifyMultiSignerExpiredKeyUsesSigningTime(t *testing.T) {
	created := time.Now().Add(-72 * time.Hour)
	e := newTestEntity(t, created, 24*time.Hour)
	signedAt := created.Add(time.Hour)

	dir := makeDir(t, meetingFiles())
	if _, err := Prepare(dir, []SignerSpec{{Role: "Ordförande", PublicKey: mustArmor(e)}}, PrepareOptions{
		Now: func() time.Time { return signedAt },
	}); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if _, err := Sign(dir, timedSigner{NewEntitySigner(e), signedAt}, SignOptions{}); err != nil {
		t.Fatalf("Sign: %v", err)
	}
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{fingerprintOf(e)}})
	if !r.OK() {
		t.Fatalf("en signatur gjord innan nyckeln gick ut underkändes: %v", r.Problems)
	}

	// En signatur gjord efter utgången underkänns.
	if _, err := Sign(dir, timedSigner{NewEntitySigner(e), created.Add(48 * time.Hour)}, SignOptions{Force: true}); err == nil {
		t.Fatal("Sign godtog en signatur gjord efter att nyckeln gick ut")
	}
}

func TestSignRejections(t *testing.T) {
	people := board(t)

	t.Run("inte signerare", func(t *testing.T) {
		dir := preparedDir(t, people)
		other := newPerson(t, "Mallory", "X")
		if _, err := Sign(dir, other.signer(), SignOptions{}); !errors.Is(err, ErrNotASigner) {
			t.Fatalf("förväntade ErrNotASigner, fick %v", err)
		}
	})

	t.Run("redan signerat", func(t *testing.T) {
		dir := preparedDir(t, people)
		if _, err := Sign(dir, people[0].signer(), SignOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := Sign(dir, people[0].signer(), SignOptions{}); !errors.Is(err, ErrAlreadySigned) {
			t.Fatalf("förväntade ErrAlreadySigned, fick %v", err)
		}
		if _, err := Sign(dir, people[0].signer(), SignOptions{Force: true}); err != nil {
			t.Fatalf("Sign med Force: %v", err)
		}
	})

	t.Run("ändrat arkiv", func(t *testing.T) {
		for name, change := range map[string]func(dir string){
			"ändrad fil":  func(dir string) { _ = os.WriteFile(filepath.Join(dir, "protokoll.pdf"), []byte("x"), 0o644) },
			"tillagd fil": func(dir string) { _ = os.WriteFile(filepath.Join(dir, "ny.pdf"), []byte("x"), 0o644) },
			"borttagen fil": func(dir string) {
				_ = os.Remove(filepath.Join(dir, "bilagor", "budget.pdf"))
			},
		} {
			t.Run(name, func(t *testing.T) {
				dir := preparedDir(t, people)
				change(dir)
				if _, err := Sign(dir, people[0].signer(), SignOptions{}); !errors.Is(err, ErrArchiveChanged) {
					t.Fatalf("förväntade ErrArchiveChanged, fick %v", err)
				}
				if _, err := os.Stat(filepath.Join(dir, SignaturesDir)); !os.IsNotExist(err) {
					t.Error("en signatur skrevs trots att arkivet hade ändrats")
				}
			})
		}
	})

	t.Run("inte förberett", func(t *testing.T) {
		for name, dir := range map[string]string{
			"inget manifest":          makeDir(t, meetingFiles()),
			"förseglat med version 1": sealedDir(t, meetingFiles(), Options{}),
		} {
			if _, err := Sign(dir, people[0].signer(), SignOptions{}); !errors.Is(err, ErrNotMultiSigner) {
				t.Errorf("%s: förväntade ErrNotMultiSigner, fick %v", name, err)
			}
		}
	})

	t.Run("signatur med fel nyckel", func(t *testing.T) {
		dir := preparedDir(t, people)
		other := newPerson(t, "Mallory", "X")
		liar := lyingSigner{other.signer(), people[0].fp()}
		_, err := Sign(dir, liar, SignOptions{})
		if err == nil || !strings.Contains(err.Error(), "kunde inte verifieras") {
			t.Fatalf("förväntade fel om signaturen, fick %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(SignaturePath(people[0].fp())))); !os.IsNotExist(err) {
			t.Error("en ogiltig signatur sparades")
		}
	})

	t.Run("ZIP i mappen", func(t *testing.T) {
		dir := preparedDir(t, people)
		if _, err := Sign(dir, people[0].signer(), SignOptions{ZIPPath: filepath.Join(dir, "x.zip")}); err == nil {
			t.Fatal("ZIP i den förseglade mappen godtogs")
		}
	})
}

func TestReadStatus(t *testing.T) {
	people := board(t)
	dir := preparedDir(t, people)
	if _, err := Sign(dir, people[0].signer(), SignOptions{}); err != nil {
		t.Fatal(err)
	}
	// Bertils signaturfil får Annas signatur, som inte är gjord med hans nyckel.
	sig, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(SignaturePath(people[0].fp()))))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(SignaturePath(people[1].fp()))), sig, 0o644); err != nil {
		t.Fatal(err)
	}

	st, err := ReadStatus(dir)
	if err != nil {
		t.Fatalf("ReadStatus: %v", err)
	}
	want := []SignerState{SignerSigned, SignerInvalid, SignerPending}
	for i, s := range st.Signers {
		if s.State != want[i] {
			t.Errorf("signerare %d: State = %s, vill ha %s (%s)", i, s.State, want[i], s.Problem)
		}
	}
	if st.Signers[0].SignedAt.IsZero() {
		t.Error("SignedAt saknas")
	}
	if st.Signers[1].Problem == "" {
		t.Error("Problem saknas för den ogiltiga signaturen")
	}
	if st.SignedCount() != 1 || st.Complete() {
		t.Errorf("SignedCount = %d, Complete = %v", st.SignedCount(), st.Complete())
	}

	if _, err := ReadStatus(makeDir(t, meetingFiles())); !errors.Is(err, ErrNotMultiSigner) {
		t.Errorf("förväntade ErrNotMultiSigner för en mapp utan manifest, fick %v", err)
	}
}

func TestPackage(t *testing.T) {
	people := board(t)
	dir := preparedDir(t, people)
	zipPath := filepath.Join(t.TempDir(), "paket.zip")

	signAll(t, dir, people[:2])
	if err := Package(dir, zipPath); err == nil || !strings.Contains(err.Error(), "2 av 3") {
		t.Fatalf("förväntade fel om ofullständigt arkiv, fick %v", err)
	}
	signAll(t, dir, people[2:])
	if err := Package(dir, zipPath); err != nil {
		t.Fatalf("Package: %v", err)
	}
	if r := mustVerify(t, zipPath, VerifyOptions{TrustedFingerprints: fps(people)}); !r.OK() {
		t.Fatalf("ZIP-arkivet godkändes inte: %v", r.Problems)
	}
}

func TestSealReplacesMultiSignerPreparation(t *testing.T) {
	people := board(t)
	dir := preparedDir(t, people)
	signAll(t, dir, people[:1])

	if _, err := Seal(dir, testSigner(t), Options{}); !errors.Is(err, ErrAlreadySealed) {
		t.Fatalf("förväntade ErrAlreadySealed, fick %v", err)
	}
	if _, err := Seal(dir, testSigner(t), Options{Force: true}); err != nil {
		t.Fatalf("Seal med Force: %v", err)
	}
	for _, name := range []string{KeysDir, SignaturesDir} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s finns kvar efter förseglingen", name)
		}
	}
	if paths := manifestPaths(t, dir); slices.ContainsFunc(paths, func(p string) bool {
		return strings.HasPrefix(p, KeysDir+"/") || strings.HasPrefix(p, SignaturesDir+"/")
	}) {
		t.Errorf("manifestet innehåller filer från förberedelsen: %v", paths)
	}
	if r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}}); !r.OK() {
		t.Fatalf("arkivet godkändes inte: %v %v", r.Problems, r.Unexpected)
	}
}

func TestReadKeysMultipleBlocks(t *testing.T) {
	people := board(t)
	var data []byte
	for _, p := range people {
		data = append(data, []byte("kommentar före blocket\n")...)
		data = append(data, p.publicKey()...)
	}
	el, err := readKeys(data)
	if err != nil {
		t.Fatalf("readKeys: %v", err)
	}
	if len(el) != 3 {
		t.Fatalf("läste %d nycklar, förväntade 3", len(el))
	}
	// Utan radbrytning mellan blocken, som när armor-filer utan avslutande
	// radbrytning slås ihop.
	joined := bytes.TrimSuffix(people[0].publicKey(), []byte("\n"))
	joined = append(joined, people[1].publicKey()...)
	if el, err := readKeys(joined); err != nil || len(el) != 2 {
		t.Errorf("sammanslagna block utan radbrytning: %d nycklar, %v", len(el), err)
	}
	if _, err := readKeys([]byte("-----BEGIN PGP PUBLIC KEY BLOCK-----\nabc")); err == nil {
		t.Error("ett block utan slut godtogs")
	}
}

func TestVerifyMultiSignerTimestamps(t *testing.T) {
	people := board(t)
	dir := preparedDir(t, people)
	signAll(t, dir, people)
	// En tidsstämpel för den första signaturen. Innehållet kontrolleras
	// inte när OTS är avstängt.
	ots := filepath.Join(dir, filepath.FromSlash(SignatureTimestampPath(people[0].fp())))
	if err := os.WriteFile(ots, []byte("ots"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: fps(people)})
	if !r.OK() {
		t.Fatalf("tidsstämpeln underkände arkivet: %v %v", r.Problems, r.Unexpected)
	}
	want := []TimestampStatus{TimestampNotChecked, TimestampMissing, TimestampMissing}
	for i, s := range r.Signers {
		if s.Timestamp != want[i] {
			t.Errorf("signerare %d: Timestamp = %s, vill ha %s", i, s.Timestamp, want[i])
		}
	}
	if r.Timestamp != TimestampMissing {
		t.Errorf("sammanlagd Timestamp = %s, vill ha %s", r.Timestamp, TimestampMissing)
	}

	st, err := ReadStatus(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Signers[0].Timestamped || st.Signers[1].Timestamped {
		t.Errorf("Timestamped stämmer inte: %+v", st.Signers)
	}

	zipPath := filepath.Join(t.TempDir(), "paket.zip")
	if err := Package(dir, zipPath); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(zipNames(t, zipPath), SignatureTimestampPath(people[0].fp())) {
		t.Error("ZIP saknar tidsstämpeln")
	}
}

func TestPrepareRejectsKeyCreatedAfterPreparation(t *testing.T) {
	p := newPerson(t, "Anna Andersson", "Mötesordförande")
	dir := makeDir(t, meetingFiles())
	before := keyCreated.Add(-time.Hour)

	_, err := Prepare(dir, []SignerSpec{p.spec()}, PrepareOptions{Now: func() time.Time { return before }})
	if err == nil || !strings.Contains(err.Error(), "skapad") {
		t.Fatalf("förväntade fel om att nyckeln är skapad i framtiden, fick %v", err)
	}
}
