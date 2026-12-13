package seal

import (
	"bytes"
	"crypto"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	pgperrors "github.com/ProtonMail/go-crypto/openpgp/errors"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// Regler som go-crypto v1 inte tillämpar vid verifiering av avskilda
// signaturer, och som docctl därför kontrollerar själv. Se
// docs/manifest-format.md avsnitt 5 och 6.
var (
	// errMultipleSignatures returneras när en signaturfil innehåller mer
	// än ett paket. Då är det oklart vilken signatur som gäller.
	errMultipleSignatures = errors.New("signaturfilen innehåller flera paket, förväntade exakt en signatur")
	// errWeakAlgorithm returneras när signaturen eller nyckeln använder en
	// algoritm som inte längre anses säker.
	errWeakAlgorithm = errors.New("svag algoritm")
	// errHardRevoked returneras när nyckeln har återkallats på ett sätt som
	// gör alla dess signaturer ogiltiga, oavsett när de skapades.
	errHardRevoked = errors.New("nyckeln är återkallad, och återkallelsen gäller alla signaturer")
)

// minRSABits är minsta godtagna storlek på en RSA-nyckel.
const minRSABits = 2048

// acceptedHashes är hashalgoritmerna som godtas i signaturer.
var acceptedHashes = map[crypto.Hash]bool{
	crypto.SHA256:   true,
	crypto.SHA384:   true,
	crypto.SHA512:   true,
	crypto.SHA3_256: true,
	crypto.SHA3_512: true,
}

// checkedSignature är resultatet av checkDetached.
type checkedSignature struct {
	// Key är nyckeln som signaturen verifierades med, eller nil.
	Key *openpgp.Entity
	// Sig är signaturpaketet, eller nil om det inte kunde läsas.
	Sig *packet.Signature
	// LaterRevocation är en mjuk återkallelse (superseded eller retired)
	// som skapades efter signaturen. Signaturen är giltig, men dess tid är
	// signerarens eget påstående och kan bara bekräftas med ett tidsbevis.
	LaterRevocation *packet.Signature
}

// checkDetached verifierar en ASCII-armerad avskild signatur över message
// mot keyring. Nyckelns giltighet bedöms vid signaturens skapandetid. Utöver
// go-crypto:s kontroller krävs exakt ett signaturpaket, godtagbara
// algoritmer och att nyckeln inte är hårt återkallad.
func checkDetached(keyring openpgp.EntityList, message, armored []byte) (checkedSignature, error) {
	var res checkedSignature
	body, err := dearmorSignature(armored)
	if err != nil {
		return res, fmt.Errorf("signaturen kunde inte läsas: %w", err)
	}
	sig, err := singleSignaturePacket(body)
	if err != nil {
		return res, err
	}
	res.Sig = sig
	if !acceptedHashes[sig.Hash] {
		return res, fmt.Errorf("%w: signaturen använder hashalgoritmen %s", errWeakAlgorithm, sig.Hash.String())
	}

	cfg := &packet.Config{Time: func() time.Time { return sig.CreationTime }}
	_, key, err := openpgp.VerifyDetachedSignature(keyring, bytes.NewReader(message), bytes.NewReader(body), cfg)
	res.Key = key
	if err != nil {
		return res, err
	}

	signing := signingPublicKey(key, sig)
	for _, pk := range []*packet.PublicKey{key.PrimaryKey, signing} {
		if err := checkKeyAlgorithm(pk); err != nil {
			return res, err
		}
	}

	revocations := key.Revocations
	if signing != key.PrimaryKey {
		for _, sub := range key.Subkeys {
			if sub.PublicKey == signing {
				revocations = append(append([]*packet.Signature{}, revocations...), sub.Revocations...)
			}
		}
	}
	for _, rev := range revocations {
		if isHardRevocation(rev) {
			return res, fmt.Errorf("%w (skäl: %s)", errHardRevoked, revocationReasonText(rev))
		}
		// Mjuka återkallelser före signaturen har go-crypto redan avvisat.
		if res.LaterRevocation == nil || rev.CreationTime.Before(res.LaterRevocation.CreationTime) {
			res.LaterRevocation = rev
		}
	}
	return res, nil
}

// singleSignaturePacket läser exakt ett signaturpaket ur body.
func singleSignaturePacket(body []byte) (*packet.Signature, error) {
	r := packet.NewReader(bytes.NewReader(body))
	p, err := r.Next()
	if err != nil {
		return nil, fmt.Errorf("signaturen kunde inte läsas: %w", err)
	}
	sig, ok := p.(*packet.Signature)
	if !ok {
		return nil, errors.New("filen innehåller ingen signatur")
	}
	if _, err := r.Next(); err != io.EOF {
		return nil, errMultipleSignatures
	}
	return sig, nil
}

// signingPublicKey returnerar nyckeln (primärnyckeln eller en undernyckel)
// som skapade sig.
func signingPublicKey(e *openpgp.Entity, sig *packet.Signature) *packet.PublicKey {
	for _, sub := range e.Subkeys {
		if matchesIssuer(sub.PublicKey, sig) {
			return sub.PublicKey
		}
	}
	return e.PrimaryKey
}

func matchesIssuer(pk *packet.PublicKey, sig *packet.Signature) bool {
	if sig.IssuerFingerprint != nil {
		return bytes.Equal(sig.IssuerFingerprint, pk.Fingerprint)
	}
	return sig.IssuerKeyId != nil && *sig.IssuerKeyId == pk.KeyId
}

// checkKeyAlgorithm avvisar nyckelalgoritmer och nyckelstorlekar som inte
// längre anses säkra: DSA, ElGamal och RSA under 2048 bitar.
func checkKeyAlgorithm(pk *packet.PublicKey) error {
	switch pk.PubKeyAlgo {
	case packet.PubKeyAlgoEdDSA, packet.PubKeyAlgoEd25519, packet.PubKeyAlgoEd448, packet.PubKeyAlgoECDSA:
		return nil
	case packet.PubKeyAlgoRSA, packet.PubKeyAlgoRSASignOnly:
		bits, err := pk.BitLength()
		if err != nil {
			return keyError{fmt.Errorf("kunde inte läsa storleken på RSA-nyckeln %X: %w", pk.Fingerprint, err)}
		}
		if bits < minRSABits {
			return keyError{fmt.Errorf("%w: RSA-nyckeln %X har %d bitar, minst %d krävs", errWeakAlgorithm, pk.Fingerprint, bits, minRSABits)}
		}
		return nil
	default:
		return keyError{fmt.Errorf("%w: nyckelalgoritmen %d godtas inte", errWeakAlgorithm, pk.PubKeyAlgo)}
	}
}

// keyError markerar ett fel som gäller nyckeln och inte själva signaturen.
type keyError struct{ error }

func (e keyError) Unwrap() error { return e.error }

// signatureErrorCheck returnerar kontrollen som ett fel från checkDetached
// underkänner: nyckelns giltighet om felet gäller nyckeln (återkallad,
// utgången eller svag), annars signaturen.
func signatureErrorCheck(err error) CheckID {
	var ke keyError
	switch {
	case errors.As(err, &ke),
		errors.Is(err, errHardRevoked),
		errors.Is(err, pgperrors.ErrKeyRevoked),
		errors.Is(err, pgperrors.ErrKeyExpired):
		return CheckKey
	}
	return CheckSignature
}

// isHardRevocation rapporterar om en återkallelse gör alla nyckelns
// signaturer ogiltiga. Enligt RFC 9580 avsnitt 5.2.3.31 är bara
// "superseded" och "retired" mjuka. En återkallelse utan skäl, med
// "no reason", "compromised" eller ett okänt skäl är hård.
func isHardRevocation(rev *packet.Signature) bool {
	if rev.RevocationReason == nil {
		return true
	}
	switch *rev.RevocationReason {
	case packet.KeySuperseded, packet.KeyRetired:
		return false
	}
	return true
}

func revocationReasonText(rev *packet.Signature) string {
	if rev.RevocationReason == nil {
		return "inget skäl angivet"
	}
	switch *rev.RevocationReason {
	case packet.NoReason:
		return "inget skäl angivet"
	case packet.KeySuperseded:
		return "ersatt av en ny nyckel"
	case packet.KeyCompromised:
		return "röjd"
	case packet.KeyRetired:
		return "inte längre i bruk"
	}
	return fmt.Sprintf("okänt skäl %d", *rev.RevocationReason)
}

// describeSignatureError översätter ett fel från checkDetached.
func describeSignatureError(err error) string {
	switch {
	case errors.Is(err, pgperrors.ErrUnknownIssuer):
		return "signaturen är inte gjord med den förväntade nyckeln"
	case errors.Is(err, errHardRevoked):
		return "signeringsnyckeln är återkallad: " + err.Error()
	case errors.Is(err, pgperrors.ErrKeyRevoked):
		return "signeringsnyckeln var återkallad när signaturen skapades"
	case errors.Is(err, pgperrors.ErrKeyExpired):
		return "signeringsnyckeln hade gått ut när signaturen skapades"
	case errors.Is(err, pgperrors.ErrSignatureExpired):
		return "signaturen hade gått ut"
	case errors.Is(err, errWeakAlgorithm), errors.Is(err, errMultipleSignatures):
		return err.Error()
	default:
		return fmt.Sprintf("signaturen är ogiltig, manifestet har ändrats efter signeringen: %v", err)
	}
}

// laterRevocationWarning beskriver en mjuk återkallelse efter signaturen.
func laterRevocationWarning(who string, c checkedSignature) string {
	return fmt.Sprintf("nyckeln för %s återkallades %s (%s), efter signaturens angivna tid %s. Signaturtiden är signerarens eget påstående och bekräftas bara av ett tidsbevis från före återkallelsen",
		who, c.LaterRevocation.CreationTime.Format(time.RFC3339), revocationReasonText(c.LaterRevocation),
		c.Sig.CreationTime.Format(time.RFC3339))
}
