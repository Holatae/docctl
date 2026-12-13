package seal

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	pgperrors "github.com/ProtonMail/go-crypto/openpgp/errors"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
)

// Mappar i arkivroten för arkiv med flera signerare (formatversion 2).
const (
	// KeysDir innehåller signerarnas publika nycklar, KeysDir/<FP>.asc.
	// Nycklarna ingår i manifestets filförteckning.
	KeysDir = "keys"
	// SignaturesDir innehåller en avskild signatur per signerare,
	// SignaturesDir/<FP>.sig, och eventuellt en tidsstämpel <FP>.sig.ots.
	// Mappen står utanför manifestet.
	SignaturesDir = "signatures"
)

var (
	// ErrAlreadyPrepared returneras av Prepare när mappen redan är
	// förberedd eller förseglad och PrepareOptions.Force inte är satt.
	ErrAlreadyPrepared = errors.New("arkivet är redan förberett för signering eller förseglat")
	// ErrNotMultiSigner returneras när ett arkiv inte är förberett för
	// flera signerare (formatversion 2).
	ErrNotMultiSigner = errors.New("arkivet är inte förberett för signering med flera personer")
	// ErrNotASigner returneras av Sign när nyckeln inte står bland
	// signerarna i manifestet.
	ErrNotASigner = errors.New("nyckeln står inte bland signerarna för det här arkivet")
	// ErrAlreadySigned returneras av Sign när signeraren redan har signerat
	// och SignOptions.Force inte är satt.
	ErrAlreadySigned = errors.New("du har redan signerat det här arkivet")
	// ErrArchiveChanged returneras av Sign när arkivets filer inte längre
	// stämmer med manifestet.
	ErrArchiveChanged = errors.New("arkivet har ändrats sedan det förbereddes för signering")
)

// KeyPath returnerar sökvägen (med '/') till signerarens publika nyckel i
// ett arkiv med flera signerare.
func KeyPath(fingerprint string) string { return KeysDir + "/" + fingerprint + ".asc" }

// SignaturePath returnerar sökvägen (med '/') till signerarens signatur i
// ett arkiv med flera signerare.
func SignaturePath(fingerprint string) string {
	return SignaturesDir + "/" + fingerprint + ".sig"
}

// SignatureTimestampPath returnerar sökvägen (med '/') till tidsstämpeln för
// signerarens signatur.
func SignatureTimestampPath(fingerprint string) string { return SignaturePath(fingerprint) + ".ots" }

// SignerSpec beskriver en person som ska signera.
type SignerSpec struct {
	// Role är signerarens roll, t.ex. "Mötesordförande" eller "Justerare".
	Role string
	// Name är signerarens namn. Tomt betyder namnet i nyckelns primära
	// användar-ID.
	Name string
	// PublicKey är signerarens publika nyckel, ASCII-armerad eller binär.
	// Filen får bara innehålla en nyckel.
	PublicKey []byte
}

// PrepareOptions styr Prepare.
type PrepareOptions struct {
	// Force tillåter att en mapp som redan är förberedd eller förseglad
	// förbereds om. Alla befintliga signaturer tas bort.
	Force bool
	// Exclude utesluter filer och mappar (relativ sökväg med '/') från
	// manifestet, utöver förseglingsfilerna och systemfiler som .DS_Store.
	Exclude func(rel string) bool
	// Now ger tiden för förberedelsen. nil betyder time.Now.
	Now func() time.Time
	// Texts är manifestets texter. nil betyder SwedishTexts.
	Texts *Texts
	// Generator skrivs i manifestet som programmet som förberedde arkivet.
	Generator string
	// Metadata är extra fält i manifestets metadatablock.
	Metadata []MetadataField
	// Log tar emot förloppsmeddelanden. nil betyder inga meddelanden.
	Log io.Writer
}

// PrepareResult beskriver ett förberett arkiv.
type PrepareResult struct {
	// Dir är mappens absoluta sökväg.
	Dir string
	// PreparedAt är tiden som står i manifestet.
	PreparedAt time.Time
	// Signers är signerarna i manifestet.
	Signers []SignerEntry
	// Files är manifestets filförteckning, sorterad på sökväg.
	Files []FileEntry
}

// Prepare förbereder dir för signering med flera personer. Manifestet
// (formatversion 2) får filernas hashar och listan över signerare, och
// signerarnas publika nycklar sparas i KeysDir. Därefter signerar varje
// person med Sign.
//
// Varje nyckel måste vara giltig och kunna signera när arkivet förbereds, och
// samma nyckel får bara förekomma en gång.
func Prepare(dir string, signers []SignerSpec, opts PrepareOptions) (*PrepareResult, error) {
	dir, err := checkDir(dir)
	if err != nil {
		return nil, err
	}
	if len(signers) == 0 {
		return nil, errors.New("ange minst en signerare")
	}

	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	preparedAt := now().Truncate(time.Second)
	texts := SwedishTexts
	if opts.Texts != nil {
		texts = *opts.Texts
	}
	logf := logger(opts.Log)

	if !opts.Force {
		for _, name := range []string{ManifestName, SignatureName, TimestampName, PublicKeyName, KeysDir, SignaturesDir} {
			if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
				return nil, fmt.Errorf("%w (%s finns redan)", ErrAlreadyPrepared, name)
			}
		}
	}

	logf("✍️  Förbereder arkivet för signering...")

	entries := make([]SignerEntry, 0, len(signers))
	keyFiles := map[string][]byte{}
	for i, spec := range signers {
		entry, pub, err := prepareSigner(spec, preparedAt)
		if err != nil {
			return nil, fmt.Errorf("signerare %d (%s): %w", i+1, signerText(spec.Role), err)
		}
		if _, dup := keyFiles[entry.Fingerprint]; dup {
			return nil, fmt.Errorf("nyckeln %s förekommer flera gånger bland signerarna", entry.Fingerprint)
		}
		keyFiles[entry.Fingerprint] = pub
		entries = append(entries, entry)
		logf("   -> %s: %s (%s)", entry.Role, entry.Name, entry.Fingerprint)
	}

	files, err := collectFiles(dir, multiExclude(opts.Exclude, true))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, ErrEmpty
	}

	sums := make([]FileEntry, 0, len(files)+len(keyFiles))
	for fp, pub := range keyFiles {
		sums = append(sums, FileEntry{KeyPath(fp), hashBytes(pub)})
	}
	for _, f := range files {
		sum, err := HashFile(f.disk)
		if err != nil {
			return nil, fmt.Errorf("kunde inte hasha %s: %w", f.Path, err)
		}
		sums = append(sums, FileEntry{f.Path, sum})
	}
	sort.Slice(sums, func(i, j int) bool { return sums[i].Path < sums[j].Path })

	manifest, err := buildMultiManifest(sums, preparedAt, opts.Generator, entries, opts.Metadata, texts)
	if err != nil {
		return nil, err
	}

	// Allt är förberett i minnet. Nycklarna skrivs till en temporär mapp
	// innan något gammalt tas bort.
	tmpKeys, err := os.MkdirTemp(dir, tempPrefix+"keys-")
	if err != nil {
		return nil, fmt.Errorf("kunde inte skapa temporär nyckelmapp: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpKeys) }()
	if err := os.Chmod(tmpKeys, 0o755); err != nil {
		return nil, fmt.Errorf("kunde inte sätta rättigheter på nyckelmappen: %w", err)
	}
	for fp, pub := range keyFiles {
		if err := os.WriteFile(filepath.Join(tmpKeys, fp+".asc"), pub, 0o644); err != nil {
			return nil, fmt.Errorf("kunde inte skriva nyckeln %s: %w", fp, err)
		}
	}

	// Gamla signaturer tas bort först och manifestet sist, så att ett
	// avbrott aldrig lämnar signaturer som pekar på ett nytt manifest.
	for _, name := range []string{SignaturesDir, SignatureName, TimestampName, ManifestName, PublicKeyName, KeysDir} {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			return nil, fmt.Errorf("kunde inte ta bort gamla %s: %w", name, err)
		}
	}
	if err := os.Rename(tmpKeys, filepath.Join(dir, KeysDir)); err != nil {
		return nil, fmt.Errorf("kunde inte spara nycklarna: %w", err)
	}
	if err := replaceFiles(dir, []namedData{{ManifestName, manifest}}); err != nil {
		return nil, err
	}

	logf("✅ Arkivet är förberett. %d personer ska signera.", len(entries))
	return &PrepareResult{Dir: dir, PreparedAt: preparedAt, Signers: entries, Files: sums}, nil
}

// prepareSigner kontrollerar en signerare och returnerar posten i manifestet
// och den publika nyckeln i ASCII-armor.
func prepareSigner(spec SignerSpec, now time.Time) (SignerEntry, []byte, error) {
	role := signerText(spec.Role)
	if role == "" {
		return SignerEntry{}, nil, errors.New("rollen saknas")
	}
	e, err := readSingleKey(spec.PublicKey)
	if err != nil {
		return SignerEntry{}, nil, err
	}
	if err := checkSignerKey(e, now); err != nil {
		return SignerEntry{}, nil, err
	}
	name := signerText(spec.Name)
	if name == "" {
		if id := e.PrimaryIdentity(); id != nil && id.UserId != nil {
			name = signerText(id.UserId.Name)
			if name == "" {
				name = signerText(id.UserId.Email)
			}
		}
	}
	if name == "" {
		return SignerEntry{}, nil, errors.New("namnet saknas och nyckeln har inget namn")
	}
	pub, err := armorPublicKey(e)
	if err != nil {
		return SignerEntry{}, nil, err
	}
	return SignerEntry{Fingerprint: fingerprintOf(e), Role: role, Name: name}, pub, nil
}

// SignOptions styr Sign.
type SignOptions struct {
	// Force ersätter en befintlig signatur från samma signerare.
	Force bool
	// OTS tidsstämplar signaturen med OpenTimestamps om programmet ots finns.
	OTS bool
	// ZIPPath är sökvägen till ett ZIP-arkiv som skapas om alla har
	// signerat efter den här signaturen. Tomt betyder inget ZIP.
	ZIPPath string
	// Log tar emot förloppsmeddelanden. nil betyder inga meddelanden.
	Log io.Writer
}

// SignResult beskriver en genomförd signering.
type SignResult struct {
	// Dir är mappens absoluta sökväg.
	Dir string
	// Signer är signeraren enligt manifestet.
	Signer SignerEntry
	// Timestamped är sant om en OpenTimestamps-fil skapades.
	Timestamped bool
	// Status är arkivets status efter signeringen.
	Status *Status
	// ZIPPath är sökvägen till det skapade ZIP-arkivet, eller tomt.
	ZIPPath string
	// Warnings innehåller problem som inte stoppade signeringen.
	Warnings []string
}

// Sign lägger till signerarens signatur i ett arkiv som har förberetts med
// Prepare. Signaturen skrivs bara om nyckeln står bland signerarna, stämmer
// med nyckeln i KeysDir och om arkivets filer fortfarande stämmer med
// manifestet.
//
// Misslyckas ZIP-paketeringen returneras både ett SignResult och ett fel:
// signaturen är då sparad men paketet saknas.
func Sign(dir string, signer Signer, opts SignOptions) (*SignResult, error) {
	if signer == nil {
		return nil, errors.New("ingen signeringsnyckel angiven")
	}
	dir, err := checkDir(dir)
	if err != nil {
		return nil, err
	}
	zipPath, err := checkZIPPath(dir, opts.ZIPPath)
	if err != nil {
		return nil, err
	}
	logf := logger(opts.Log)
	fsys := os.DirFS(dir)

	manifest, m, err := readMultiManifest(fsys)
	if err != nil {
		return nil, err
	}

	fp := strings.ToUpper(signer.Fingerprint())
	var entry *SignerEntry
	for i := range m.Signers {
		if m.Signers[i].Fingerprint == fp {
			entry = &m.Signers[i]
		}
	}
	if entry == nil {
		return nil, fmt.Errorf("%w (%s)", ErrNotASigner, fp)
	}

	logf("✍️  Signerar som %s: %s...", entry.Role, entry.Name)

	// Signera aldrig något annat än det som förbereddes.
	check := &Report{}
	checkFiles(fsys, check, m)
	if msg := describeChanges(check); msg != "" {
		return nil, fmt.Errorf("%w: %s", ErrArchiveChanged, msg)
	}

	keyring, err := keyringFromArchive(fsys, *entry)
	if err != nil {
		return nil, err
	}

	sigFile := filepath.Join(dir, filepath.FromSlash(SignaturePath(fp)))
	if _, err := os.Stat(sigFile); err == nil && !opts.Force {
		return nil, ErrAlreadySigned
	}

	sig, err := signer.SignDetached(manifest)
	if err != nil {
		return nil, err
	}
	// Kontrollera signaturen innan den sparas, så att en signerare som
	// t.ex. använder fel undernyckel upptäcks direkt.
	if _, _, err := verifyAtSigningTime(keyring, manifest, sig); err != nil {
		return nil, fmt.Errorf("den nya signaturen kunde inte verifieras mot %s: %w", KeyPath(fp), err)
	}

	sigDir := filepath.Join(dir, SignaturesDir)
	if err := os.MkdirAll(sigDir, 0o755); err != nil {
		return nil, fmt.Errorf("kunde inte skapa %s: %w", SignaturesDir, err)
	}
	if err := replaceFiles(sigDir, []namedData{{fp + ".sig", sig}}); err != nil {
		return nil, err
	}
	otsFile := sigFile + ".ots"
	if err := os.Remove(otsFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("kunde inte ta bort gammal tidsstämpel: %w", err)
	}

	res := &SignResult{Dir: dir, Signer: *entry}
	if opts.OTS {
		if _, err := exec.LookPath("ots"); err != nil {
			res.Warnings = append(res.Warnings, "programmet 'ots' (opentimestamps-client) saknas, ingen tidsstämpel skapades")
			logf("   💡 Tips: Installera 'opentimestamps-client' för att få gratis, kryptografiska tidsstämplar!")
		} else if err := runOTS(sigFile); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("OpenTimestamps misslyckades: %v", err))
			logf("   ⚠️ OpenTimestamps misslyckades, hoppar över tidsstämpel: %v", err)
		} else {
			res.Timestamped = true
			logf("   ✅ Tidsstämpel skapad.")
		}
	}

	res.Status, err = statusFS(fsys, dir)
	if err != nil {
		return res, err
	}
	logf("   -> %d av %d har signerat.", res.Status.SignedCount(), len(res.Status.Signers))

	if res.Status.Complete() && zipPath != "" {
		logf("   -> Alla har signerat. Paketerar AIP (Archival Information Package)...")
		if err := writeMultiZip(dir, m, res.Status, zipPath); err != nil {
			return res, fmt.Errorf("signaturen sparades men ZIP-paketet kunde inte skapas: %w", err)
		}
		res.ZIPPath = zipPath
		logf("   -> ZIP sparad som: %s", filepath.Base(zipPath))
	}
	if res.Status.Complete() {
		logf("✅ Alla har signerat. Arkivet är låst.")
	}
	return res, nil
}

// Package skapar ett ZIP-arkiv av ett arkiv med flera signerare där alla har
// signerat. Det behövs om ZIP inte skapades när den sista signerade.
func Package(dir, zipPath string) error {
	dir, err := checkDir(dir)
	if err != nil {
		return err
	}
	zipPath, err = checkZIPPath(dir, zipPath)
	if err != nil {
		return err
	}
	if zipPath == "" {
		return errors.New("ange en sökväg för ZIP-arkivet")
	}
	fsys := os.DirFS(dir)
	_, m, err := readMultiManifest(fsys)
	if err != nil {
		return err
	}
	st, err := statusFS(fsys, dir)
	if err != nil {
		return err
	}
	if !st.Complete() {
		return fmt.Errorf("alla har inte signerat än (%d av %d)", st.SignedCount(), len(st.Signers))
	}
	return writeMultiZip(dir, m, st, zipPath)
}

// writeMultiZip paketerar manifestets filer, manifestet och signaturerna.
func writeMultiZip(dir string, m *Manifest, st *Status, zipPath string) error {
	files := []fileRef{{Path: ManifestName, disk: filepath.Join(dir, ManifestName)}}
	for _, f := range m.Files {
		files = append(files, fileRef{Path: f.Path, disk: filepath.Join(dir, filepath.FromSlash(f.Path))})
	}
	for _, s := range st.Signers {
		files = append(files, fileRef{Path: SignaturePath(s.Fingerprint), disk: filepath.Join(dir, filepath.FromSlash(SignaturePath(s.Fingerprint)))})
		if s.Timestamped {
			files = append(files, fileRef{Path: SignatureTimestampPath(s.Fingerprint), disk: filepath.Join(dir, filepath.FromSlash(SignatureTimestampPath(s.Fingerprint)))})
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return writeZip(files, zipPath)
}

// SignerState är en signerares status.
type SignerState string

const (
	// SignerSigned betyder att signaturen finns och är giltig.
	SignerSigned SignerState = "signerad"
	// SignerPending betyder att signaturen saknas.
	SignerPending SignerState = "väntar"
	// SignerInvalid betyder att signaturen finns men inte är giltig.
	SignerInvalid SignerState = "ogiltig"
)

// SignerStatus är status för en signerare.
type SignerStatus struct {
	SignerEntry
	// State är signerarens status.
	State SignerState
	// SignedAt är signaturens skapandetid, om signaturen finns.
	SignedAt time.Time
	// Timestamped är sant om det finns en OpenTimestamps-fil för signaturen.
	Timestamped bool
	// Problem beskriver varför signaturen är ogiltig.
	Problem string
}

// Status är signeringsstatus för ett arkiv med flera signerare.
type Status struct {
	// Dir är mappens absoluta sökväg.
	Dir string
	// Manifest är det tolkade manifestet.
	Manifest *Manifest
	// Signers är signerarna i manifestets ordning.
	Signers []SignerStatus
}

// SignedCount returnerar antalet giltiga signaturer.
func (s *Status) SignedCount() int {
	n := 0
	for _, st := range s.Signers {
		if st.State == SignerSigned {
			n++
		}
	}
	return n
}

// Complete rapporterar om alla signerare har giltiga signaturer.
func (s *Status) Complete() bool {
	return len(s.Signers) > 0 && s.SignedCount() == len(s.Signers)
}

// ReadStatus visar vem som har signerat ett arkiv som har förberetts med
// Prepare. Varje signatur kontrolleras mot nyckeln i KeysDir, men arkivets
// filer kontrolleras inte. Använd Verify för en fullständig kontroll.
func ReadStatus(dir string) (*Status, error) {
	dir, err := checkDir(dir)
	if err != nil {
		return nil, err
	}
	return statusFS(os.DirFS(dir), dir)
}

func statusFS(fsys fs.FS, dir string) (*Status, error) {
	manifest, m, err := readMultiManifest(fsys)
	if err != nil {
		return nil, err
	}
	st := &Status{Dir: dir, Manifest: m}
	for _, entry := range m.Signers {
		s, _ := checkSigner(fsys, manifest, entry, nil)
		st.Signers = append(st.Signers, s)
	}
	return st, nil
}

// checkSigner kontrollerar en signerares signatur i fsys. Är keyring tom
// används nyckeln i arkivets KeysDir. Den returnerade entiteten är nyckeln
// som signaturen verifierades med.
func checkSigner(fsys fs.FS, manifest []byte, entry SignerEntry, keyring openpgp.EntityList) (SignerStatus, *openpgp.Entity) {
	s := SignerStatus{SignerEntry: entry, State: SignerPending}
	if _, err := fs.Stat(fsys, SignatureTimestampPath(entry.Fingerprint)); err == nil {
		s.Timestamped = true
	}
	sig, err := readLimited(fsys, SignaturePath(entry.Fingerprint))
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	s.State = SignerInvalid
	if err != nil {
		s.Problem = fmt.Sprintf("signaturen kunde inte läsas: %v", err)
		return s, nil
	}
	if len(keyring) == 0 {
		keyring, err = keyringFromArchive(fsys, entry)
		if err != nil {
			s.Problem = err.Error()
			return s, nil
		}
	}
	key, sigPacket, err := verifyAtSigningTime(keyring, manifest, sig)
	if sigPacket != nil {
		s.SignedAt = sigPacket.CreationTime
	}
	if err != nil {
		s.Problem = err.Error()
		return s, key
	}
	if got := fingerprintOf(key); got != entry.Fingerprint {
		s.Problem = fmt.Sprintf("signaturen är gjord med nyckeln %s, inte med %s", got, entry.Fingerprint)
		return s, key
	}
	s.State = SignerSigned
	return s, key
}

// verifyAtSigningTime kontrollerar en avskild signatur över message.
// Nyckelns giltighet bedöms vid signaturens skapandetid, så att en nyckel som
// har gått ut senare inte gör signaturen ogiltig. En nyckel som har
// återkallats som röjd underkänner alltid signaturen.
func verifyAtSigningTime(keyring openpgp.EntityList, message, sig []byte) (*openpgp.Entity, *packet.Signature, error) {
	sigPacket, err := readSignaturePacket(sig)
	if err != nil {
		return nil, nil, fmt.Errorf("signaturen kunde inte läsas: %w", err)
	}
	body, err := dearmorSignature(sig)
	if err != nil {
		return nil, sigPacket, fmt.Errorf("signaturen kunde inte läsas: %w", err)
	}
	cfg := &packet.Config{Time: func() time.Time { return sigPacket.CreationTime }}
	_, key, err := openpgp.VerifyDetachedSignature(keyring, bytes.NewReader(message), bytes.NewReader(body), cfg)
	if err != nil {
		return key, sigPacket, errors.New(describeSignatureError(err))
	}
	return key, sigPacket, nil
}

// describeSignatureError översätter ett fel från signaturkontrollen.
func describeSignatureError(err error) string {
	switch {
	case errors.Is(err, pgperrors.ErrUnknownIssuer):
		return "signaturen är inte gjord med den förväntade nyckeln"
	case errors.Is(err, pgperrors.ErrKeyRevoked):
		return "signeringsnyckeln är återkallad (som röjd, eller före signeringen)"
	case errors.Is(err, pgperrors.ErrKeyExpired):
		return "signeringsnyckeln hade gått ut när signaturen skapades"
	case errors.Is(err, pgperrors.ErrSignatureExpired):
		return "signaturen hade gått ut"
	default:
		return fmt.Sprintf("signaturen är ogiltig, manifestet har ändrats efter signeringen: %v", err)
	}
}

// readMultiManifest läser och tolkar manifestet i fsys och kräver
// formatversion 2.
func readMultiManifest(fsys fs.FS) ([]byte, *Manifest, error) {
	data, err := readLimited(fsys, ManifestName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, fmt.Errorf("%w (%s saknas)", ErrNotMultiSigner, ManifestName)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("kunde inte läsa %s: %w", ManifestName, err)
	}
	if !isMultiManifest(data) {
		return nil, nil, ErrNotMultiSigner
	}
	m, err := ParseManifest(data)
	if err != nil {
		return nil, nil, fmt.Errorf("manifestet kunde inte tolkas: %w", err)
	}
	return data, m, nil
}

// isMultiManifest rapporterar om data ser ut som ett manifest med flera
// signerare, även om det inte går att tolka.
func isMultiManifest(data []byte) bool {
	return bytes.Contains(data, []byte("\n"+signersFence+"\n"))
}

// keyringFromArchive läser signerarens nyckel från arkivets KeysDir och
// kontrollerar att den har fingeravtrycket som står i manifestet.
func keyringFromArchive(fsys fs.FS, entry SignerEntry) (openpgp.EntityList, error) {
	data, err := readLimited(fsys, KeyPath(entry.Fingerprint))
	if err != nil {
		return nil, fmt.Errorf("signerarens nyckel %s kunde inte läsas: %w", KeyPath(entry.Fingerprint), err)
	}
	e, err := readSingleKey(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", KeyPath(entry.Fingerprint), err)
	}
	if got := fingerprintOf(e); got != entry.Fingerprint {
		return nil, fmt.Errorf("%s innehåller nyckeln %s", KeyPath(entry.Fingerprint), got)
	}
	return openpgp.EntityList{e}, nil
}

// describeChanges sammanfattar ändrade, saknade och okända filer i r, eller
// returnerar "" om arkivet stämmer med manifestet.
func describeChanges(r *Report) string {
	var parts []string
	if len(r.Modified) > 0 {
		parts = append(parts, "ändrade filer: "+strings.Join(r.Modified, ", "))
	}
	if len(r.Missing) > 0 {
		parts = append(parts, "saknade filer: "+strings.Join(r.Missing, ", "))
	}
	if len(r.Unexpected) > 0 {
		parts = append(parts, "filer som inte fanns när arkivet förbereddes: "+strings.Join(r.Unexpected, ", "))
	}
	parts = append(parts, r.Problems...)
	return strings.Join(parts, "; ")
}

// multiExclude returnerar en Exclude-funktion som utesluter mapparna för
// nycklar och signaturer i roten och temporära mappar från förseglingen,
// utöver det som exclude anger. Med keys=false tas KeysDir med.
func multiExclude(exclude func(string) bool, keys bool) func(string) bool {
	return func(rel string) bool {
		top, _, _ := strings.Cut(rel, "/")
		if top == SignaturesDir || (keys && top == KeysDir) {
			return true
		}
		if top == rel && strings.HasPrefix(rel, tempPrefix) {
			return true
		}
		return exclude != nil && exclude(rel)
	}
}

// isMultiSealPath rapporterar om rel är en fil som får finnas utanför
// manifestet i ett arkiv med flera signerare: manifestet självt samt
// signaturer och tidsstämplar för signerarna i m.
func isMultiSealPath(rel string, m *Manifest) bool {
	if rel == ManifestName {
		return true
	}
	if path.Dir(rel) != SignaturesDir {
		return false
	}
	for _, s := range m.Signers {
		if rel == SignaturePath(s.Fingerprint) || rel == SignatureTimestampPath(s.Fingerprint) {
			return true
		}
	}
	return false
}

// readSingleKey läser exakt en nyckel, ASCII-armerad eller binär.
func readSingleKey(data []byte) (*openpgp.Entity, error) {
	el, err := readKeys(data)
	if err != nil {
		return nil, err
	}
	if len(el) != 1 {
		return nil, fmt.Errorf("förväntade en nyckel men hittade %d", len(el))
	}
	return el[0], nil
}

// readKeys läser alla nycklar i data, ASCII-armerade (ett eller flera block)
// eller binära.
func readKeys(data []byte) (openpgp.EntityList, error) {
	if !bytes.Contains(data, []byte("-----BEGIN PGP")) {
		el, err := openpgp.ReadKeyRing(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("ingen giltig OpenPGP-nyckel: %w", err)
		}
		return el, nil
	}
	// ReadArmoredKeyRing läser bara det första blocket, så varje block
	// avkodas för sig. Annars skulle t.ex. "cat a.asc b.asc" tyst tappa b.
	var all openpgp.EntityList
	rest := data
	for {
		start := bytes.Index(rest, []byte("-----BEGIN PGP"))
		if start < 0 {
			break
		}
		rest = rest[start:]
		// Blocket slutar med "-----END PGP ...-----". Det kan följas direkt
		// av nästa block utan radbrytning om filerna saknar avslutande
		// radbrytning.
		marker := []byte("-----END PGP")
		end := bytes.Index(rest, marker)
		if end < 0 {
			return nil, errors.New("ett nyckelblock avslutas aldrig")
		}
		closing := bytes.Index(rest[end+len(marker):], []byte("-----"))
		if closing < 0 {
			return nil, errors.New("ett nyckelblock avslutas aldrig")
		}
		blockEnd := end + len(marker) + closing + len("-----")
		block := append(append([]byte{}, rest[:blockEnd]...), '\n')
		rest = rest[blockEnd:]

		b, err := armor.Decode(bytes.NewReader(block))
		if err != nil {
			return nil, fmt.Errorf("ogiltigt nyckelblock: %w", err)
		}
		if b.Type != openpgp.PublicKeyType && b.Type != openpgp.PrivateKeyType {
			return nil, fmt.Errorf("blocket %q är ingen nyckel", b.Type)
		}
		el, err := openpgp.ReadKeyRing(b.Body)
		if err != nil {
			return nil, fmt.Errorf("ingen giltig OpenPGP-nyckel: %w", err)
		}
		all = append(all, el...)
	}
	if len(all) == 0 {
		return nil, errors.New("ingen giltig OpenPGP-nyckel")
	}
	return all, nil
}

// checkSignerKey kontrollerar att nyckeln kan signera vid tiden now.
func checkSignerKey(e *openpgp.Entity, now time.Time) error {
	if e.Revoked(now) {
		return errors.New("nyckeln är återkallad")
	}
	selfSig, identity := e.PrimarySelfSignature()
	if selfSig == nil {
		return errors.New("nyckeln saknar en giltig självsignatur")
	}
	if identity != nil && identity.Revoked(now) {
		return errors.New("nyckelns identitet är återkallad")
	}
	// KeyExpired är sant även för en nyckel som är skapad efter now, och
	// då finns inget utgångsdatum att visa.
	if e.PrimaryKey.CreationTime.After(now) {
		return fmt.Errorf("nyckeln är skapad %s, efter %s. Kontrollera datorns klocka",
			e.PrimaryKey.CreationTime.Format("2006-01-02 15:04"), now.Format("2006-01-02 15:04"))
	}
	if e.PrimaryKey.KeyExpired(selfSig, now) {
		expiry := e.PrimaryKey.CreationTime.Add(time.Duration(*selfSig.KeyLifetimeSecs) * time.Second)
		return fmt.Errorf("nyckeln gick ut %s", expiry.Format("2006-01-02"))
	}
	if _, ok := e.SigningKey(now); !ok {
		return errors.New("nyckeln saknar en giltig signeringsnyckel")
	}
	return nil
}

// armorPublicKey returnerar den publika delen av e i ASCII-armor.
func armorPublicKey(e *openpgp.Entity) ([]byte, error) {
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

func fingerprintOf(e *openpgp.Entity) string {
	return strings.ToUpper(hex.EncodeToString(e.PrimaryKey.Fingerprint))
}

// checkDir gör dir absolut och kontrollerar att det är en mapp.
func checkDir(dir string) (string, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("ogiltig sökväg: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("hittar inte mappen: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s är inte en mapp", dir)
	}
	return dir, nil
}

// checkZIPPath gör zipPath absolut och kontrollerar att den inte ligger i
// dir. Tomt betyder inget ZIP.
func checkZIPPath(dir, zipPath string) (string, error) {
	if zipPath == "" {
		return "", nil
	}
	abs, err := filepath.Abs(zipPath)
	if err != nil {
		return "", fmt.Errorf("ogiltig sökväg för ZIP: %w", err)
	}
	if rel, err := filepath.Rel(dir, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("ZIP-arkivet får inte ligga i mappen som förseglas")
	}
	return abs, nil
}

func logger(w io.Writer) func(format string, args ...any) {
	return func(format string, args ...any) {
		if w != nil {
			_, _ = fmt.Fprintf(w, format+"\n", args...)
		}
	}
}
