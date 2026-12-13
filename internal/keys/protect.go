package keys

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"github.com/ProtonMail/go-crypto/openpgp/s2k"
)

// MinPassphraseLength är minsta längd på lösenfrasen för nya nycklar. En
// lösenfras är det enda som skyddar nyckeln om nyckelfilen läcker, och den
// kan då prövas offline utan begränsning.
const MinPassphraseLength = 12

// ValidatePassphrase kontrollerar att en ny lösenfras är tillräckligt lång.
func ValidatePassphrase(passphrase string) error {
	if utf8.RuneCountInString(passphrase) < MinPassphraseLength {
		return fmt.Errorf("lösenfrasen måste vara minst %d tecken. Flera ord fungerar bra, t.ex. fyra slumpvis valda ord", MinPassphraseLength)
	}
	return nil
}

// protectionConfig är skyddet för nya privata nycklar: Argon2 som S2K och
// AEAD (OCB med AES-256) enligt RFC 9580. Argon2 med 64 MiB minne och tre
// pass gör varje gissning dyr, och AEAD upptäcker manipulerade nyckelfiler.
func protectionConfig() *packet.Config {
	return &packet.Config{
		DefaultCipher: packet.CipherAES256,
		S2KConfig: &s2k.Config{
			S2KMode:      s2k.Argon2S2K,
			Argon2Config: &s2k.Argon2Config{}, // standard: 3 pass, 4 trådar, 64 MiB
		},
		AEADConfig: &packet.AEADConfig{DefaultMode: packet.AEADModeOCB},
	}
}

// encryptEntity krypterar alla privata nycklar i e med passphrase och
// skyddet i protectionConfig.
func encryptEntity(e *openpgp.Entity, passphrase []byte) error {
	if err := e.EncryptPrivateKeys(passphrase, protectionConfig()); err != nil {
		return fmt.Errorf("kunde inte kryptera nyckeln: %w", err)
	}
	return nil
}

// Värden i ett hemligt nyckelpaket (RFC 9580 avsnitt 5.5.3).
const (
	s2kUsageAEAD = 253
	s2kUsageCFB  = 254
	s2kTypeArgon = 4
)

// HasWeakProtection rapporterar om den privata nyckeln i filePath skyddas
// med något annat än Argon2 och AEAD, till exempel det äldre skyddet med
// iterated S2K som docctl använde tidigare. Sådana nycklar bör krypteras om
// med Reprotect.
func HasWeakProtection(filePath string) (bool, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return false, fmt.Errorf("kunde inte läsa nyckelfilen: %w", err)
	}
	block, err := armor.Decode(bytes.NewReader(data))
	if err != nil {
		return false, fmt.Errorf("nyckelfilen är inte ASCII-armerad: %w", err)
	}
	found := false
	r := packet.NewOpaqueReader(block.Body)
	for {
		op, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return false, fmt.Errorf("kunde inte läsa nyckelfilen: %w", err)
		}
		// 5 = hemlig nyckel, 7 = hemlig undernyckel.
		if op.Tag != 5 && op.Tag != 7 {
			continue
		}
		found = true
		strong, err := strongSecretKeyPacket(op)
		if err != nil {
			return false, err
		}
		if !strong {
			return true, nil
		}
	}
	if !found {
		return false, errors.New("filen innehåller ingen privat nyckel")
	}
	return false, nil
}

// strongSecretKeyPacket rapporterar om ett hemligt nyckelpaket (v4) skyddas
// med AEAD och Argon2. Den publika delen av paketet har samma längd som
// motsvarande publika nyckelpaket, så längden räknas fram genom att den
// publika delen serialiseras.
func strongSecretKeyPacket(op *packet.OpaquePacket) (bool, error) {
	contents := op.Contents
	p, err := op.Parse()
	if err != nil {
		return false, fmt.Errorf("kunde inte läsa den privata nyckeln: %w", err)
	}
	priv, ok := p.(*packet.PrivateKey)
	if !ok {
		return false, errors.New("oväntat paket i nyckelfilen")
	}
	if priv.Version != 4 {
		// docctl skapar bara v4-nycklar. Okända versioner räknas som svaga
		// tills de stöds uttryckligen.
		return false, nil
	}
	var pub bytes.Buffer
	if err := priv.PublicKey.Serialize(&pub); err != nil {
		return false, err
	}
	pubOp, err := packet.NewOpaqueReader(&pub).Next()
	if err != nil {
		return false, err
	}
	i := len(pubOp.Contents)
	if i+3 >= len(contents) {
		return false, nil
	}
	if contents[i] != s2kUsageAEAD {
		return false, nil
	}
	// Efter s2k usage 253 följer chiffer, AEAD-läge, (v4: ingen längd) och
	// S2K-typ.
	return contents[i+3] == s2kTypeArgon, nil
}

// Reprotect krypterar om den privata nyckeln i filePath med det moderna
// skyddet (Argon2 och AEAD) och lösenfrasen newPassphrase. Den nya filen
// kontrolleras genom att den läses och låses upp igen innan den ersätter
// den gamla, så att nyckeln aldrig går förlorad.
func Reprotect(filePath string, oldPassphrase, newPassphrase []byte) error {
	if err := ValidatePassphrase(string(newPassphrase)); err != nil {
		return err
	}
	f, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("kunde inte öppna nyckelfilen: %w", err)
	}
	entities, err := openpgp.ReadArmoredKeyRing(f)
	_ = f.Close()
	if err != nil || len(entities) != 1 {
		return fmt.Errorf("filen %s innehåller inte exakt en OpenPGP-nyckel", filePath)
	}
	e := entities[0]
	if e.PrivateKey == nil {
		return fmt.Errorf("filen %s innehåller ingen privat nyckel", filePath)
	}
	if err := e.DecryptPrivateKeys(oldPassphrase); err != nil {
		return errors.New("fel lösenfras")
	}
	if err := encryptEntity(e, newPassphrase); err != nil {
		return err
	}
	data, err := armorPrivate(e)
	if err != nil {
		return err
	}

	// Kontrollera resultatet innan något skrivs över.
	check, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(data))
	if err != nil || len(check) != 1 {
		return errors.New("den omkrypterade nyckeln kunde inte läsas, den gamla filen är orörd")
	}
	if !bytes.Equal(check[0].PrimaryKey.Fingerprint, e.PrimaryKey.Fingerprint) {
		return errors.New("den omkrypterade nyckeln fick ett annat fingeravtryck, den gamla filen är orörd")
	}
	if err := check[0].DecryptPrivateKeys(newPassphrase); err != nil {
		return fmt.Errorf("den omkrypterade nyckeln kunde inte låsas upp, den gamla filen är orörd: %w", err)
	}

	// En privat nyckel ska bara kunna läsas av ägaren, även om den gamla
	// filen hade vidare rättigheter.
	return writeFileAtomic(filePath, data, 0o600)
}

// armorPrivate returnerar den privata nyckeln e i ASCII-armor.
func armorPrivate(e *openpgp.Entity) ([]byte, error) {
	var b bytes.Buffer
	w, err := armor.Encode(&b, openpgp.PrivateKeyType, nil)
	if err != nil {
		return nil, fmt.Errorf("kunde inte skapa armor-writer: %w", err)
	}
	if err := e.SerializePrivateWithoutSigning(w, nil); err != nil {
		_ = w.Close()
		return nil, fmt.Errorf("kunde inte serialisera nyckeln: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	b.WriteByte('\n')
	return b.Bytes(), nil
}
