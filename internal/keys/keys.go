package keys

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

type KeyMeta struct {
	OrgID string
	// Fingerprint är hela fingeravtrycket (40 hex-tecken för v4-nycklar).
	// Det är det som identifierar nyckeln och som ska stå i nyckelkontraktet.
	Fingerprint string
	// ShortFP är de sista 8 hex-tecknen (32 bitar). Det används i filnamn och
	// som komplement i gränssnittet, men går att kollidera och får aldrig
	// ensamt identifiera en nyckel.
	ShortFP   string
	Name      string
	Label     string
	Email     string
	Created   time.Time
	ExpiresAt *time.Time
	FilePath  string
}

// EnvKeysDir är miljövariabeln som kan ange en annan plats för
// nyckelförrådet, t.ex. ett krypterat USB-minne.
const EnvKeysDir = "DOCCTL_KEYS_DIR"

// DefaultDir returnerar nyckelförrådet: $DOCCTL_KEYS_DIR om den är satt,
// annars docctl/keys i användarens konfigurationskatalog
// (~/.config/docctl/keys på Linux). Förrådet ligger utanför arbetsytan, så
// att privata nycklar inte följer med när arbetsytan synkas eller delas.
func DefaultDir() (string, error) {
	if dir := os.Getenv(EnvKeysDir); dir != "" {
		return filepath.Abs(dir)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("hittar ingen konfigurationskatalog för nyckelförrådet, ange %s: %w", EnvKeysDir, err)
	}
	return filepath.Join(base, "docctl", "keys"), nil
}

// LegacyDir är nyckelförrådets plats i arbetsytan före version 2026-12.
// Nycklar där flyttas med MigrateLegacy.
func LegacyDir(projectRoot string) string {
	return filepath.Join(projectRoot, ".keys")
}

func fullFingerprint(fp []byte) string {
	return strings.ToUpper(hex.EncodeToString(fp))
}

// FormatFingerprint delar upp ett fingeravtryck i block om fyra tecken,
// t.ex. "B45B 6781 8018 218A …", som gpg visar det.
func FormatFingerprint(fp string) string {
	var blocks []string
	for len(fp) > 4 {
		blocks = append(blocks, fp[:4])
		fp = fp[4:]
	}
	if fp != "" {
		blocks = append(blocks, fp)
	}
	return strings.Join(blocks, " ")
}

func shortFingerprint(fp []byte) string {
	full := strings.ToUpper(hex.EncodeToString(fp))
	if len(full) >= 8 {
		return full[len(full)-8:]
	}
	return full
}

// GenerateKey skapar en ny Ed25519-nyckel för orgID, skyddad med
// passphrase (se protectionConfig), och ett återkallningscertifikat bredvid.
// Användar-ID:t blir "name (label) <email>", där label och email kan vara
// tomma. Användar-ID:t följer med varje arkiv som signeras och kan inte
// raderas därifrån, så email bör normalt vara tom.
func GenerateKey(storeDir, orgID, name, label, email string, passphrase []byte, expiresAt *time.Time) (shortFP string, err error) {
	if err := ValidatePassphrase(string(passphrase)); err != nil {
		return "", err
	}
	cfg := &packet.Config{Algorithm: packet.PubKeyAlgoEdDSA}
	if expiresAt != nil {
		secs := uint32(time.Until(*expiresAt).Seconds())
		cfg.KeyLifetimeSecs = secs
	}
	entity, err := openpgp.NewEntity(name, label, email, cfg)
	if err != nil {
		return "", fmt.Errorf("kunde inte generera nyckel: %w", err)
	}

	fp := entity.PrimaryKey.Fingerprint
	shortFP = shortFingerprint(fp)

	keysDir := storeDir
	if err := os.MkdirAll(keysDir, 0700); err != nil {
		return "", fmt.Errorf("kunde inte skapa nyckelkatalog: %w", err)
	}

	// Generera återkallningscertifikat INNAN privatnyckeln krypteras (krypteringen nollsätter PrivateKey.PrivateKey).
	if err := entity.RevokeKey(packet.KeyCompromised, "Nyckeln har förlorats eller röjts", nil); err != nil {
		return "", fmt.Errorf("kunde inte generera återkallningscertifikat: %w", err)
	}
	revSig := entity.Revocations[0]
	entity.Revocations = nil // Rensa så certifikatet inte bäddas in i nyckelfilen

	// Filnamnen bygger på det korta fingeravtrycket. O_EXCL ser till att en
	// befintlig nyckel aldrig skrivs över om två nycklar skulle få samma.
	keyPath := filepath.Join(keysDir, fmt.Sprintf("%s_%s.asc", orgID, shortFP))
	if _, err := os.Stat(keyPath); err == nil {
		return "", fmt.Errorf("det finns redan en nyckel med det korta fingeravtrycket %s, försök igen", shortFP)
	}

	revPath := filepath.Join(keysDir, fmt.Sprintf("%s_%s_REVOKE.asc", orgID, shortFP))
	fRev, err := os.OpenFile(revPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("det finns redan ett återkallningscertifikat med det korta fingeravtrycket %s, försök igen", shortFP)
	}
	if err != nil {
		return "", fmt.Errorf("kunde inte skapa återkallningsfil: %w", err)
	}
	wRev, err := armor.Encode(fRev, "PGP REVOCATION CERTIFICATE", nil)
	if err != nil {
		_ = fRev.Close()
		return "", fmt.Errorf("kunde inte skapa armor-writer för återkallning: %w", err)
	}
	if err := revSig.Serialize(wRev); err != nil {
		_ = wRev.Close()
		_ = fRev.Close()
		return "", fmt.Errorf("kunde inte serialisera återkallningscertifikat: %w", err)
	}
	_ = wRev.Close()
	_ = fRev.Close()

	if err := encryptEntity(entity, passphrase); err != nil {
		return "", err
	}

	f, err := os.OpenFile(keyPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("det finns redan en nyckel med det korta fingeravtrycket %s, försök igen", shortFP)
	}
	if err != nil {
		return "", fmt.Errorf("kunde inte skapa nyckelfil: %w", err)
	}
	defer f.Close()

	w, err := armor.Encode(f, "PGP PRIVATE KEY BLOCK", nil)
	if err != nil {
		return "", fmt.Errorf("kunde inte skapa armor-writer: %w", err)
	}
	if err := entity.SerializePrivateWithoutSigning(w, nil); err != nil {
		_ = w.Close()
		return "", fmt.Errorf("kunde inte serialisera nyckel: %w", err)
	}
	if err := w.Close(); err != nil {
		return "", err
	}

	return shortFP, nil
}

// ListKeysForOrg returnerar de egna nycklarna för orgID i storeDir.
func ListKeysForOrg(storeDir, orgID string) ([]KeyMeta, error) {
	keysDir := storeDir
	pattern := filepath.Join(keysDir, orgID+"_*.asc")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}

	var result []KeyMeta
	for _, path := range matches {
		meta, err := readKeyMeta(path)
		if err != nil {
			continue
		}
		// Globben matchar även andra föreningar vars ID börjar likadant
		// (t.ex. "Test" och "Test_2"), så jämför det exakta org-ID:t.
		if meta.OrgID != orgID {
			continue
		}
		result = append(result, meta)
	}
	return result, nil
}

// ListAllKeys returnerar alla egna nycklar i storeDir.
func ListAllKeys(storeDir string) ([]KeyMeta, error) {
	keysDir := storeDir
	pattern := filepath.Join(keysDir, "*.asc")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	var result []KeyMeta
	for _, path := range matches {
		meta, err := readKeyMeta(path)
		if err != nil {
			continue
		}
		result = append(result, meta)
	}
	return result, nil
}

func readKeyMeta(path string) (KeyMeta, error) {
	f, err := os.Open(path)
	if err != nil {
		return KeyMeta{}, err
	}
	defer f.Close()

	entities, err := openpgp.ReadArmoredKeyRing(f)
	if err != nil || len(entities) == 0 {
		return KeyMeta{}, fmt.Errorf("kunde inte läsa nyckel från %s", path)
	}

	e := entities[0]

	// Extrahera orgID från filnamnet: {orgID}_{fp}.asc
	base := strings.TrimSuffix(filepath.Base(path), ".asc")
	orgID := ""
	if idx := strings.LastIndex(base, "_"); idx > 0 {
		orgID = base[:idx]
	}

	meta := KeyMeta{
		OrgID:       orgID,
		Fingerprint: fullFingerprint(e.PrimaryKey.Fingerprint),
		ShortFP:     shortFingerprint(e.PrimaryKey.Fingerprint),
		Created:     e.PrimaryKey.CreationTime,
		FilePath:    path,
	}

	for _, uid := range e.Identities {
		meta.Name = uid.UserId.Name
		meta.Label = uid.UserId.Comment
		meta.Email = uid.UserId.Email
		if uid.SelfSignature != nil && uid.SelfSignature.KeyLifetimeSecs != nil && *uid.SelfSignature.KeyLifetimeSecs > 0 {
			t := e.PrimaryKey.CreationTime.Add(time.Duration(*uid.SelfSignature.KeyLifetimeSecs) * time.Second)
			meta.ExpiresAt = &t
		}
		break
	}

	return meta, nil
}

// LoadAndUnlock läser en privat nyckel från filePath, låser upp den med lösenfrasen pin
// och kontrollerar att den går att signera med just nu. Nyckeln avvisas om
// filen saknar privat nyckel, om nyckeln har gått ut eller är återkallad,
// eller om den saknar en användbar signeringsnyckel.
func LoadAndUnlock(filePath string, pin []byte) (*openpgp.Entity, error) {
	return loadAndUnlockAt(filePath, pin, time.Now())
}

func loadAndUnlockAt(filePath string, pin []byte, now time.Time) (*openpgp.Entity, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("kunde inte öppna nyckelfil: %w", err)
	}
	defer f.Close()

	entities, err := openpgp.ReadArmoredKeyRing(f)
	if err != nil || len(entities) == 0 {
		return nil, fmt.Errorf("filen %s innehåller ingen giltig OpenPGP-nyckel", filePath)
	}
	if len(entities) > 1 {
		return nil, fmt.Errorf("filen %s innehåller %d nycklar, förväntade en", filePath, len(entities))
	}

	e := entities[0]

	if e.PrivateKey == nil {
		return nil, fmt.Errorf("filen %s innehåller ingen privat nyckel (är det en publik nyckel?)", filePath)
	}

	if err := checkUsable(e, now); err != nil {
		return nil, err
	}

	if e.PrivateKey.Encrypted {
		if err := e.PrivateKey.Decrypt(pin); err != nil {
			return nil, fmt.Errorf("fel lösenfras")
		}
	}
	for _, sub := range e.Subkeys {
		if sub.PrivateKey != nil && sub.PrivateKey.Encrypted && !sub.PrivateKey.Dummy() {
			if err := sub.PrivateKey.Decrypt(pin); err != nil {
				return nil, fmt.Errorf("kunde inte låsa upp undernyckel %X: %w", sub.PublicKey.KeyId, err)
			}
		}
	}

	signingKey, ok := e.SigningKey(now)
	if !ok {
		return nil, fmt.Errorf("nyckeln saknar en giltig signeringsnyckel")
	}
	if signingKey.PrivateKey == nil || signingKey.PrivateKey.Dummy() || signingKey.PrivateKey.Encrypted {
		return nil, fmt.Errorf("filen saknar den privata delen av signeringsnyckeln")
	}

	return e, nil
}

// checkUsable ger ett begripligt fel om nyckeln är återkallad, har gått ut
// eller saknar en signeringsnyckel vid tidpunkten now.
func checkUsable(e *openpgp.Entity, now time.Time) error {
	if e.Revoked(now) {
		return fmt.Errorf("nyckeln är återkallad och kan inte användas för att signera")
	}

	selfSig, identity := e.PrimarySelfSignature()
	if selfSig == nil {
		return fmt.Errorf("nyckeln saknar en giltig självsignatur")
	}
	if identity != nil && identity.Revoked(now) {
		return fmt.Errorf("nyckelns identitet är återkallad och kan inte användas för att signera")
	}
	if e.PrimaryKey.CreationTime.After(now) {
		return fmt.Errorf("nyckeln är skapad i framtiden (%s), kontrollera datorns klocka",
			e.PrimaryKey.CreationTime.Format("2006-01-02 15:04"))
	}
	if e.PrimaryKey.KeyExpired(selfSig, now) {
		expiry := e.PrimaryKey.CreationTime.Add(time.Duration(*selfSig.KeyLifetimeSecs) * time.Second)
		return fmt.Errorf("nyckeln gick ut %s och kan inte användas för att signera", expiry.Format("2006-01-02"))
	}
	if selfSig.SigExpired(now) {
		return fmt.Errorf("nyckelns självsignatur har gått ut och nyckeln kan inte användas för att signera")
	}
	if _, ok := e.SigningKey(now); !ok {
		return fmt.Errorf("nyckeln saknar en giltig signeringsnyckel")
	}
	return nil
}
