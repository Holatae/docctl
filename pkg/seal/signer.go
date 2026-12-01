package seal

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
)

// Signer skapar signaturen över manifestet. Signaturen ska vara en avskild,
// ASCII-armerad OpenPGP-signatur i binärläge (signaturtyp 0x00), så att den
// kan verifieras med vanlig gpg.
type Signer interface {
	// Fingerprint returnerar signeringscertifikatets fullständiga
	// fingeravtryck (primärnyckeln) som hex med versaler.
	Fingerprint() string
	// PublicKey returnerar den publika nyckeln i ASCII-armor. Den sparas
	// som PUBLIC_KEY.asc i arkivet.
	PublicKey() ([]byte, error)
	// SignDetached returnerar en avskild, ASCII-armerad signatur över message.
	SignDetached(message []byte) ([]byte, error)
}

// EntitySigner signerar med en upplåst OpenPGP-nyckel från ProtonMail/go-crypto.
type EntitySigner struct {
	Entity *openpgp.Entity
}

// NewEntitySigner returnerar en Signer för en upplåst privatnyckel.
func NewEntitySigner(entity *openpgp.Entity) *EntitySigner {
	return &EntitySigner{Entity: entity}
}

// Fingerprint implementerar Signer.
func (s *EntitySigner) Fingerprint() string {
	return strings.ToUpper(hex.EncodeToString(s.Entity.PrimaryKey.Fingerprint))
}

// PublicKey implementerar Signer.
func (s *EntitySigner) PublicKey() ([]byte, error) {
	var b bytes.Buffer
	w, err := armor.Encode(&b, "PGP PUBLIC KEY BLOCK", nil)
	if err != nil {
		return nil, fmt.Errorf("kunde inte skapa armor-writer: %w", err)
	}
	if err := s.Entity.Serialize(w); err != nil {
		return nil, fmt.Errorf("kunde inte exportera publik nyckel: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("kunde inte avsluta publik nyckel: %w", err)
	}
	return b.Bytes(), nil
}

// SignDetached implementerar Signer.
func (s *EntitySigner) SignDetached(message []byte) ([]byte, error) {
	var sig bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&sig, s.Entity, bytes.NewReader(message), nil); err != nil {
		return nil, fmt.Errorf("kunde inte signera manifestet: %w", err)
	}
	return sig.Bytes(), nil
}

// GPGSigner signerar via ett externt gpg-program. Det gör att nycklar i en
// befintlig gpg-nyckelring, på smartkort eller på en YubiKey kan användas,
// eftersom gpg-agent sköter PIN och hårdvara.
type GPGSigner struct {
	// Program är sökvägen till gpg. Tomt betyder "gpg" på PATH.
	Program string
	// Homedir motsvarar --homedir. Tomt betyder gpg:s standard (GNUPGHOME).
	Homedir string

	fingerprint string
}

// NewGPGSigner slår upp key (fingeravtryck, nyckel-ID eller användar-ID) bland
// de hemliga nycklarna i gpg och returnerar en Signer för den. Nyckeln måste
// matcha exakt en hemlig nyckel.
func NewGPGSigner(key, program, homedir string) (*GPGSigner, error) {
	if strings.TrimSpace(key) == "" {
		return nil, errors.New("ingen gpg-nyckel angiven")
	}
	g := &GPGSigner{Program: program, Homedir: homedir}
	out, err := g.run(nil, "--with-colons", "--fingerprint", "--list-secret-keys", "--", key)
	if err != nil {
		return nil, fmt.Errorf("hittar ingen hemlig gpg-nyckel för %q: %w", key, err)
	}
	fps := parsePrimaryFingerprints(out)
	switch len(fps) {
	case 0:
		return nil, fmt.Errorf("hittar ingen hemlig gpg-nyckel för %q", key)
	case 1:
		g.fingerprint = fps[0]
		return g, nil
	default:
		return nil, fmt.Errorf("%q matchar %d hemliga gpg-nycklar, ange hela fingeravtrycket", key, len(fps))
	}
}

// parsePrimaryFingerprints returnerar fingeravtrycken för primärnycklarna i
// utdata från gpg --with-colons --fingerprint.
func parsePrimaryFingerprints(out []byte) []string {
	var fps []string
	expectFpr := false
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		fields := strings.Split(sc.Text(), ":")
		switch fields[0] {
		case "sec", "pub":
			expectFpr = true
		case "fpr":
			if expectFpr && len(fields) > 9 {
				fps = append(fps, strings.ToUpper(fields[9]))
			}
			expectFpr = false
		case "ssb", "sub":
			expectFpr = false
		}
	}
	return fps
}

// Fingerprint implementerar Signer.
func (g *GPGSigner) Fingerprint() string { return g.fingerprint }

// PublicKey implementerar Signer.
func (g *GPGSigner) PublicKey() ([]byte, error) {
	out, err := g.run(nil, "--armor", "--export", "--", g.fingerprint)
	if err != nil {
		return nil, fmt.Errorf("kunde inte exportera publik nyckel från gpg: %w", err)
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return nil, fmt.Errorf("gpg exporterade ingen publik nyckel för %s", g.fingerprint)
	}
	return out, nil
}

// SignDetached implementerar Signer.
func (g *GPGSigner) SignDetached(message []byte) ([]byte, error) {
	out, err := g.run(message, "--armor", "--detach-sign", "--digest-algo", "SHA256",
		"--local-user", g.fingerprint, "--output", "-")
	if err != nil {
		return nil, fmt.Errorf("gpg kunde inte signera manifestet: %w", err)
	}
	return out, nil
}

func (g *GPGSigner) run(stdin []byte, args ...string) ([]byte, error) {
	program := g.Program
	if program == "" {
		program = "gpg"
	}
	if g.Homedir != "" {
		args = append([]string{"--homedir", g.Homedir}, args...)
	}
	cmd := exec.Command(program, args...)
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}
