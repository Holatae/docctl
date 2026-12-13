package seal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// wantChecks kontrollerar utfallet för de angivna kontrollerna och att
// sammanfattningen stämmer med OK.
func wantChecks(t *testing.T, r *Report, overall Outcome, want map[CheckID]Outcome) {
	t.Helper()
	if got := r.Outcome(); got != overall {
		t.Errorf("Outcome() = %q, förväntade %q\nkontroller: %+v\nproblem: %v", got, overall, r.Checks, r.Problems)
	}
	if r.Outcome() == OutcomePassed && !r.OK() {
		t.Error("Outcome() är godkänd men OK() är falsk")
	}
	for id, outcome := range want {
		c, ok := r.Check(id)
		if !ok {
			t.Errorf("kontrollen %s saknas", id)
			continue
		}
		if c.Outcome != outcome {
			t.Errorf("%s = %q, förväntade %q (%v)", id, c.Outcome, outcome, c.Reasons)
		}
		if c.Outcome != OutcomePassed && len(c.Reasons) == 0 {
			t.Errorf("%s = %q saknar motivering", id, c.Outcome)
		}
	}
}

func TestOutcomeTrustedArchivePasses(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}})
	wantChecks(t, r, OutcomePassed, map[CheckID]Outcome{
		CheckIntegrity: OutcomePassed,
		CheckSignature: OutcomePassed,
		CheckKey:       OutcomePassed,
		CheckIdentity:  OutcomePassed,
		CheckTimestamp: OutcomeIndeterminate,
	})
	if _, ok := r.Check(CheckRequirements); ok {
		t.Error("kontrollen av krav ska bara finnas för flera signerare")
	}
}

// TestOutcomeUntrustedIsIndeterminate: utan betrott fingeravtryck bevisar
// signaturen inte vem som signerade. OK är sant som tidigare, men
// sammanfattningen är "kan inte fastställas".
func TestOutcomeUntrustedIsIndeterminate(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	r := mustVerify(t, dir, VerifyOptions{})
	if !r.OK() {
		t.Fatalf("OK() ändrades: %v", r.Problems)
	}
	wantChecks(t, r, OutcomeIndeterminate, map[CheckID]Outcome{
		CheckIntegrity: OutcomePassed,
		CheckSignature: OutcomePassed,
		CheckIdentity:  OutcomeIndeterminate,
	})
}

func TestOutcomeWrongFingerprintFailsIdentity(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{strings.Repeat("A", 40)}})
	wantChecks(t, r, OutcomeFailed, map[CheckID]Outcome{
		CheckSignature: OutcomePassed,
		CheckIdentity:  OutcomeFailed,
	})
}

func TestOutcomeModifiedFileFailsIntegrity(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a", "b.pdf": "b"}, Options{})
	if err := os.WriteFile(filepath.Join(dir, "a.pdf"), []byte("ändrad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "b.pdf")); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}})
	wantChecks(t, r, OutcomeFailed, map[CheckID]Outcome{
		CheckIntegrity: OutcomeFailed,
		CheckSignature: OutcomePassed,
		CheckIdentity:  OutcomePassed,
	})
	c, _ := r.Check(CheckIntegrity)
	if got := strings.Join(c.Reasons, "\n"); !strings.Contains(got, "ändrad: a.pdf") || !strings.Contains(got, "saknas: b.pdf") {
		t.Errorf("motiveringen nämner inte filerna: %v", c.Reasons)
	}
}

func TestOutcomeTamperedManifestFailsSignature(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	path := filepath.Join(dir, ManifestName)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}})
	wantChecks(t, r, OutcomeFailed, map[CheckID]Outcome{
		CheckSignature: OutcomeFailed,
		CheckKey:       OutcomeIndeterminate,
		CheckIdentity:  OutcomeIndeterminate,
	})
}

func TestOutcomeKeyProblems(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name    string
		reason  packet.ReasonForRevocation
		key     Outcome
		overall Outcome
	}{
		// Pensionerad efter signeringen: signaturen gäller, men tiden är
		// bara signerarens påstående så länge tidsbevis saknas.
		{"pensionerad", packet.KeyRetired, OutcomeIndeterminate, OutcomeIndeterminate},
		{"röjd", packet.KeyCompromised, OutcomeFailed, OutcomeFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := newTestEntity(t, now.Add(-2*time.Hour), 0)
			dir := sealSignedAt(t, key, now.Add(-time.Hour))
			revokeAt(t, key, tc.reason, now)
			r := mustVerify(t, dir, VerifyOptions{Keyring: openpgp.EntityList{key}})
			wantChecks(t, r, tc.overall, map[CheckID]Outcome{CheckKey: tc.key})
		})
	}
}

func TestOutcomeMultiSigner(t *testing.T) {
	people := board(t)
	dir := preparedDir(t, people)
	keyring := openpgp.EntityList{}
	for _, p := range people {
		keyring = append(keyring, p.entity)
	}

	// Ingen har signerat: underlag saknas, men inget är fel.
	r := mustVerify(t, dir, VerifyOptions{Keyring: keyring})
	wantChecks(t, r, OutcomeIndeterminate, map[CheckID]Outcome{
		CheckIntegrity:    OutcomePassed,
		CheckSignature:    OutcomeIndeterminate,
		CheckRequirements: OutcomeIndeterminate,
	})
	if r.OK() {
		t.Error("ett arkiv utan signaturer godkändes av OK()")
	}

	// Två av tre har signerat.
	signAll(t, dir, people[:2])
	r = mustVerify(t, dir, VerifyOptions{Keyring: keyring})
	wantChecks(t, r, OutcomeIndeterminate, map[CheckID]Outcome{
		CheckSignature:    OutcomePassed,
		CheckIdentity:     OutcomePassed,
		CheckRequirements: OutcomeIndeterminate,
	})
	c, _ := r.Check(CheckRequirements)
	if !strings.Contains(strings.Join(c.Reasons, "\n"), people[2].name()) {
		t.Errorf("motiveringen nämner inte den som inte har signerat: %v", c.Reasons)
	}

	// Alla har signerat.
	signAll(t, dir, people[2:])
	r = mustVerify(t, dir, VerifyOptions{Keyring: keyring})
	wantChecks(t, r, OutcomePassed, map[CheckID]Outcome{
		CheckSignature:    OutcomePassed,
		CheckKey:          OutcomePassed,
		CheckIdentity:     OutcomePassed,
		CheckRequirements: OutcomePassed,
	})

	// Utan betrodda nycklar.
	r = mustVerify(t, dir, VerifyOptions{})
	wantChecks(t, r, OutcomeIndeterminate, map[CheckID]Outcome{CheckIdentity: OutcomeIndeterminate})

	// En signerares nyckel är hårt återkallad.
	revokeAt(t, people[1].entity, packet.NoReason, time.Now())
	r = mustVerify(t, dir, VerifyOptions{Keyring: keyring})
	wantChecks(t, r, OutcomeFailed, map[CheckID]Outcome{CheckKey: OutcomeFailed})
}

func TestOutcomeInvalidMultiSignature(t *testing.T) {
	people := board(t)
	dir := preparedDir(t, people)
	signAll(t, dir, people)
	// Byt Annas signatur mot Bertils.
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(SignaturePath(people[1].fp()))))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(SignaturePath(people[0].fp()))), b, 0o644); err != nil {
		t.Fatal(err)
	}
	r := mustVerify(t, dir, VerifyOptions{})
	wantChecks(t, r, OutcomeFailed, map[CheckID]Outcome{CheckSignature: OutcomeFailed})
}

// TestOutcomeNeverPassesWithProblems kontrollerar att sammanfattningen
// aldrig blir godkänd när OK är falsk, även om ett fel inte har knutits
// till en kontroll.
func TestOutcomeNeverPassesWithProblems(t *testing.T) {
	dir := sealedDir(t, map[string]string{"a.pdf": "a"}, Options{})
	r := mustVerify(t, dir, VerifyOptions{TrustedFingerprints: []string{testFingerprint(t)}})
	r.Problems = append(r.Problems, "okategoriserat fel")
	if r.Outcome() == OutcomePassed {
		t.Error("godkänd trots ett fel")
	}
}
