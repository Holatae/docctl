package keys

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
)

// maxPublicKeySize begränsar hur stor en nyckelfil som importeras får vara.
const maxPublicKeySize = 1 << 20

// SignerKey är en nyckel som kan väljas som signerare: antingen en egen
// nyckel (privat nyckel finns i .keys/) eller en importerad publik nyckel.
type SignerKey struct {
	KeyMeta
	// Own är sant om den privata nyckeln finns lokalt, så att man själv
	// kan signera med den.
	Own bool
}

// PublicKeysDir är katalogen med importerade publika nycklar. Den ligger
// under .keys/ och kommer därför aldrig med i git.
func PublicKeysDir(projectRoot string) string {
	return filepath.Join(KeysDir(projectRoot), "publika")
}

// ImportPublicKey läser en publik nyckel från path och sparar den i den
// lokala katalogen för föreningen orgID, som .keys/publika/{orgID}_{FP}.asc.
// Finns nyckeln redan ersätts den, så att t.ex. ett förlängt utgångsdatum
// kommer med.
//
// Filen avvisas om den innehåller en privat nyckel, fler än en nyckel, eller
// en nyckel som är återkallad, har gått ut eller inte kan signera.
func ImportPublicKey(projectRoot, orgID, path string) (KeyMeta, error) {
	info, err := os.Stat(path)
	if err != nil {
		return KeyMeta{}, fmt.Errorf("kunde inte läsa nyckelfilen: %w", err)
	}
	if info.Size() > maxPublicKeySize {
		return KeyMeta{}, fmt.Errorf("nyckelfilen %s är orimligt stor", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return KeyMeta{}, fmt.Errorf("kunde inte läsa nyckelfilen: %w", err)
	}
	return importPublicKeyAt(projectRoot, orgID, data, time.Now())
}

func importPublicKeyAt(projectRoot, orgID string, data []byte, now time.Time) (KeyMeta, error) {
	if err := checkOrgID(orgID); err != nil {
		return KeyMeta{}, err
	}

	entities, err := readAnyKeyRing(data)
	if err != nil {
		return KeyMeta{}, err
	}
	if len(entities) != 1 {
		return KeyMeta{}, fmt.Errorf("filen innehåller %d nycklar, förväntade en", len(entities))
	}
	e := entities[0]
	if e.PrivateKey != nil {
		return KeyMeta{}, errors.New("filen innehåller en privat nyckel. Be om den publika nyckeln i stället, och dela aldrig den privata")
	}
	if err := checkUsable(e, now); err != nil {
		return KeyMeta{}, err
	}

	pub, err := armorPublic(e)
	if err != nil {
		return KeyMeta{}, err
	}

	dir := PublicKeysDir(projectRoot)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return KeyMeta{}, fmt.Errorf("kunde inte skapa katalogen för publika nycklar: %w", err)
	}
	dest := filepath.Join(dir, fmt.Sprintf("%s_%s.asc", orgID, fullFingerprint(e.PrimaryKey.Fingerprint)))
	if err := writeFileAtomic(dest, pub, 0o600); err != nil {
		return KeyMeta{}, err
	}
	return readKeyMeta(dest)
}

// ListSignerKeys returnerar alla nycklar som kan väljas som signerare för
// föreningen orgID: egna nycklar och importerade publika nycklar. En nyckel
// som finns både som egen och importerad visas en gång, som egen. Tomt
// orgID betyder alla föreningar.
//
// Egna nycklar kommer först, därefter sorteras listan på namn.
func ListSignerKeys(projectRoot, orgID string) ([]SignerKey, error) {
	own, err := listKeyFiles(KeysDir(projectRoot), orgID)
	if err != nil {
		return nil, err
	}
	imported, err := listKeyFiles(PublicKeysDir(projectRoot), orgID)
	if err != nil {
		return nil, err
	}

	type id struct{ org, fp string }
	seen := map[id]bool{}
	var result []SignerKey
	for _, m := range own {
		seen[id{m.OrgID, m.Fingerprint}] = true
		result = append(result, SignerKey{KeyMeta: m, Own: true})
	}
	for _, m := range imported {
		if seen[id{m.OrgID, m.Fingerprint}] {
			continue
		}
		seen[id{m.OrgID, m.Fingerprint}] = true
		result = append(result, SignerKey{KeyMeta: m})
	}
	sort.SliceStable(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Own != b.Own {
			return a.Own
		}
		if a.OrgID != b.OrgID {
			return a.OrgID < b.OrgID
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		return a.Fingerprint < b.Fingerprint
	})
	return result, nil
}

// FindSignerKey letar upp en nyckel för föreningen orgID utifrån hela
// fingeravtrycket. Mellanslag och gemener i fingerprint godtas, men korta
// nyckel-ID:n gör det inte, eftersom de kan förfalskas.
func FindSignerKey(projectRoot, orgID, fingerprint string) (SignerKey, error) {
	fp, err := NormalizeFingerprint(fingerprint)
	if err != nil {
		return SignerKey{}, err
	}
	all, err := ListSignerKeys(projectRoot, orgID)
	if err != nil {
		return SignerKey{}, err
	}
	for _, k := range all {
		if k.Fingerprint == fp {
			return k, nil
		}
	}
	return SignerKey{}, fmt.Errorf("hittar ingen nyckel med fingeravtrycket %s för %s. Importera den med 'docctl key import'", FormatFingerprint(fp), orgID)
}

// NormalizeFingerprint tar bort mellanslag och kolon och gör om till
// versaler. Bara fullständiga fingeravtryck godtas (40 hex-tecken för
// v4-nycklar, 64 för v6).
func NormalizeFingerprint(fp string) (string, error) {
	n := strings.ToUpper(strings.NewReplacer(" ", "", ":", "", "\t", "").Replace(fp))
	if len(n) != 40 && len(n) != 64 {
		return "", fmt.Errorf("%q är inte ett fullständigt fingeravtryck (40 eller 64 hex-tecken)", fp)
	}
	for _, r := range n {
		if !strings.ContainsRune("0123456789ABCDEF", r) {
			return "", fmt.Errorf("%q är inte ett giltigt fingeravtryck", fp)
		}
	}
	return n, nil
}

// PublicKeyArmored returnerar den publika delen av nyckeln i filePath, som
// kan vara en egen privat nyckel eller en importerad publik nyckel.
func PublicKeyArmored(filePath string) ([]byte, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("kunde inte läsa nyckelfilen: %w", err)
	}
	entities, err := readAnyKeyRing(data)
	if err != nil {
		return nil, err
	}
	if len(entities) != 1 {
		return nil, fmt.Errorf("filen %s innehåller %d nycklar, förväntade en", filePath, len(entities))
	}
	return armorPublic(entities[0])
}

// listKeyFiles läser alla nyckelfiler {orgID}_*.asc direkt i dir. Filer som
// inte är nycklar (t.ex. återkallningscertifikat) hoppas över. Saknas dir
// returneras en tom lista.
func listKeyFiles(dir, orgID string) ([]KeyMeta, error) {
	pattern := "*.asc"
	if orgID != "" {
		pattern = orgID + "_*.asc"
	}
	matches, err := filepath.Glob(filepath.Join(dir, pattern))
	if err != nil {
		return nil, err
	}
	var result []KeyMeta
	for _, path := range matches {
		meta, err := readKeyMeta(path)
		if err != nil {
			continue
		}
		// Globben matchar även föreningar vars ID börjar likadant.
		if orgID != "" && meta.OrgID != orgID {
			continue
		}
		result = append(result, meta)
	}
	return result, nil
}

// readAnyKeyRing läser nycklar i ASCII-armor eller binärt format.
func readAnyKeyRing(data []byte) (openpgp.EntityList, error) {
	if n := bytes.Count(data, []byte("-----BEGIN PGP")); n > 0 {
		// ReadArmoredKeyRing läser bara det första blocket, så fler block
		// skulle annars tyst ignoreras.
		if n > 1 {
			return nil, fmt.Errorf("filen innehåller %d nycklar, förväntade en", n)
		}
		el, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("filen innehåller ingen giltig OpenPGP-nyckel: %w", err)
		}
		return el, nil
	}
	el, err := openpgp.ReadKeyRing(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("filen innehåller ingen giltig OpenPGP-nyckel: %w", err)
	}
	return el, nil
}

// armorPublic returnerar den publika delen av e i ASCII-armor.
func armorPublic(e *openpgp.Entity) ([]byte, error) {
	var b bytes.Buffer
	w, err := armor.Encode(&b, openpgp.PublicKeyType, nil)
	if err != nil {
		return nil, fmt.Errorf("kunde inte skapa armor-writer: %w", err)
	}
	if err := e.Serialize(w); err != nil {
		_ = w.Close()
		return nil, fmt.Errorf("kunde inte exportera publik nyckel: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("kunde inte avsluta publik nyckel: %w", err)
	}
	// armor avslutar inte med radbrytning. Med en blir filen en vanlig
	// textfil och kan slås ihop med andra nycklar med cat.
	b.WriteByte('\n')
	return b.Bytes(), nil
}

// checkOrgID kontrollerar att orgID kan användas i ett filnamn.
// Den fullständiga valideringen av org-ID görs i internal/app.
func checkOrgID(orgID string) error {
	if orgID == "" {
		return errors.New("ange vilken förening nyckeln hör till")
	}
	if strings.ContainsAny(orgID, `/\*?[]`) || orgID == "." || orgID == ".." {
		return fmt.Errorf("ogiltigt org-ID %q", orgID)
	}
	return nil
}

// writeFileAtomic skriver data till en temporär fil bredvid path och byter
// sedan namn på den, så att en befintlig fil aldrig blir halvskriven.
func writeFileAtomic(path string, data []byte, perm os.FileMode) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".import-*")
	if err != nil {
		return fmt.Errorf("kunde inte skapa temporär fil: %w", err)
	}
	tmp := f.Name()
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("kunde inte skriva nyckeln: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("kunde inte skriva nyckeln: %w", err)
	}
	if err := os.Chmod(tmp, perm); err != nil {
		return fmt.Errorf("kunde inte sätta rättigheter på nyckeln: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("kunde inte spara nyckeln: %w", err)
	}
	return nil
}
