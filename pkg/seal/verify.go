package seal

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
	pgperrors "github.com/ProtonMail/go-crypto/openpgp/errors"
	"github.com/ProtonMail/go-crypto/openpgp/packet"
	"golang.org/x/text/unicode/norm"
)

// maxSealFileSize begränsar hur mycket av manifest, signatur och publik
// nyckel som läses in i minnet.
const maxSealFileSize = 16 << 20

// VerifyOptions styr verifieringen.
type VerifyOptions struct {
	// TrustedFingerprints är fullständiga fingeravtryck (primärnyckel) som
	// signeraren måste matcha. Hämta dem från en betrodd källa, t.ex.
	// nyckelkontraktet.
	TrustedFingerprints []string
	// Keyring är betrodda publika nycklar. Anges den kontrolleras
	// signaturen mot dessa nycklar i stället för mot arkivets PUBLIC_KEY.asc.
	Keyring openpgp.EntityList
	// OTS kontrollerar ATTESTATION.md.sig.ots med programmet ots om både
	// filen och programmet finns.
	OTS bool
	// Now är verifieringstiden. nil betyder time.Now.
	Now func() time.Time
}

// TimestampStatus beskriver OpenTimestamps-beviset.
type TimestampStatus string

const (
	TimestampMissing    TimestampStatus = "saknas"
	TimestampNotChecked TimestampStatus = "inte kontrollerad"
	TimestampVerified   TimestampStatus = "verifierad"
	TimestampFailed     TimestampStatus = "kunde inte verifieras"
)

// Report är resultatet av en verifiering. Arkivet är giltigt om OK
// returnerar true. Varningar påverkar inte resultatet men ska visas.
type Report struct {
	// Source är mappen eller ZIP-filen som verifierades.
	Source string
	// Manifest är det tolkade manifestet, eller nil om det inte kunde tolkas.
	Manifest *Manifest

	// SignatureValid är sant om signaturen är kryptografiskt giltig och
	// nyckeln var giltig när signaturen skapades.
	SignatureValid bool
	// SignedAt är signaturens skapandetid enligt signaturen.
	SignedAt time.Time
	// SignerFingerprint är primärnyckelns fullständiga fingeravtryck för
	// nyckeln som signaturen verifierades med.
	SignerFingerprint string
	// SignerIdentities är användar-ID:n för signeringsnyckeln.
	SignerIdentities []string
	// Trusted är sant om signeraren matchar ett betrott fingeravtryck eller
	// en nyckel i VerifyOptions.Keyring.
	Trusted bool

	// FilesOK är antalet filer vars hash stämmer med manifestet.
	FilesOK int
	// Modified är filer vars innehåll inte stämmer med manifestet.
	Modified []string
	// Missing är filer som står i manifestet men saknas i arkivet.
	Missing []string
	// Unexpected är filer som finns i arkivet men saknas i manifestet.
	Unexpected []string

	// Signers är resultatet per signerare för ett arkiv med flera
	// signerare (formatversion 2). För formatversion 0 och 1 är listan tom
	// och resultatet står i SignerFingerprint m.fl.
	Signers []SignerReport

	// Timestamp är status för OpenTimestamps-beviset. För ett arkiv med
	// flera signerare är det den sämsta statusen bland signaturerna.
	Timestamp TimestampStatus
	// TimestampInfo är utdata från ots verify.
	TimestampInfo string

	// Problems är fel som gör att arkivet inte är giltigt.
	Problems []string
	// Warnings är förhållanden som inte underkänner arkivet men som
	// mottagaren bör känna till.
	Warnings []string
}

// SignerReport är verifieringsresultatet för en signerare i ett arkiv med
// flera signerare.
type SignerReport struct {
	SignerStatus
	// Identities är användar-ID:n för nyckeln som signaturen verifierades med.
	Identities []string
	// Trusted är sant om signeraren matchar ett betrott fingeravtryck eller
	// en nyckel i VerifyOptions.Keyring.
	Trusted bool
	// Timestamp är status för signaturens OpenTimestamps-bevis.
	Timestamp TimestampStatus
	// TimestampInfo är utdata från ots verify.
	TimestampInfo string
}

// OK rapporterar om arkivet är oförändrat och korrekt signerat.
func (r *Report) OK() bool {
	return r.SignatureValid && len(r.Problems) == 0 && len(r.Modified) == 0 &&
		len(r.Missing) == 0 && len(r.Unexpected) == 0
}

func (r *Report) problem(format string, args ...any) {
	r.Problems = append(r.Problems, fmt.Sprintf(format, args...))
}

func (r *Report) warn(format string, args ...any) {
	r.Warnings = append(r.Warnings, fmt.Sprintf(format, args...))
}

// NormalizeFingerprint tar bort mellanslag och kolon, gör om till versaler
// och kontrollerar att fingeravtrycket är fullständigt (40 hex-tecken för
// v4-nycklar, 64 för v6). Korta nyckel-ID:n godtas inte eftersom de kan
// förfalskas.
func NormalizeFingerprint(fp string) (string, error) {
	clean := strings.ToUpper(strings.NewReplacer(" ", "", ":", "", "\t", "").Replace(fp))
	clean = strings.TrimPrefix(clean, "0X")
	if !fingerprintRe.MatchString(clean) {
		return "", fmt.Errorf("%q är inget fullständigt fingeravtryck (40 eller 64 hexadecimala tecken)", fp)
	}
	return clean, nil
}

var fingerprintRe = regexp.MustCompile(`^([0-9A-F]{40}|[0-9A-F]{64})$`)

// ReadKeyring läser publika nycklar från en fil, ASCII-armerad eller binär.
func ReadKeyring(path string) (openpgp.EntityList, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	el, err := readKeys(data)
	if err != nil {
		return nil, fmt.Errorf("kunde inte läsa nycklarna i %s: %w", path, err)
	}
	return el, nil
}

// Verify verifierar ett förseglat arkiv. path är antingen arkivmappen eller
// ett ZIP-arkiv skapat av Seal.
//
// Ett fel returneras bara när verifieringen inte kunde genomföras alls, t.ex.
// om path inte finns eller saknar manifest eller signatur. Alla andra fel
// rapporteras i Report.
func Verify(path string, opts VerifyOptions) (*Report, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return VerifyDir(path, opts)
	}
	return VerifyZIP(path, opts)
}

// VerifyDir verifierar en förseglad mapp.
func VerifyDir(dir string, opts VerifyOptions) (*Report, error) {
	r := &Report{Source: dir}
	if err := verifyFS(os.DirFS(dir), r, opts); err != nil {
		return nil, err
	}
	verifyTimestamps(r, opts, os.DirFS(dir), func([]string) (string, func(), error) { return dir, func() {}, nil })
	return r, nil
}

// VerifyZIP verifierar ett ZIP-arkiv utan att packa upp det.
func VerifyZIP(zipPath string, opts VerifyOptions) (*Report, error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("kunde inte öppna ZIP-arkivet: %w", err)
	}
	defer func() { _ = zr.Close() }()

	r := &Report{Source: zipPath}
	// zip.Reader som fs.FS visar inte poster med osäkra namn, så de
	// kontrolleras här för att inget ska kunna gömmas.
	seen := map[string]bool{}
	for _, f := range zr.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !fs.ValidPath(name) || strings.Contains(f.Name, `\`) {
			r.problem("ZIP-arkivet innehåller en post med ogiltigt namn: %q", f.Name)
			continue
		}
		if seen[name] {
			r.problem("ZIP-arkivet innehåller %s flera gånger", name)
		}
		seen[name] = true
	}
	if err := verifyFS(&zr.Reader, r, opts); err != nil {
		return nil, err
	}
	verifyTimestamps(r, opts, &zr.Reader, func(names []string) (string, func(), error) {
		// ots behöver filerna på disk, så signaturen och tidsstämpeln
		// packas upp till en temporär mapp.
		tmp, err := os.MkdirTemp("", "docctl-verify-")
		if err != nil {
			return "", nil, err
		}
		cleanup := func() { _ = os.RemoveAll(tmp) }
		for _, name := range names {
			data, err := readLimited(&zr.Reader, name)
			dest := filepath.Join(tmp, filepath.FromSlash(name))
			if err == nil {
				err = os.MkdirAll(filepath.Dir(dest), 0o700)
			}
			if err == nil {
				err = os.WriteFile(dest, data, 0o600)
			}
			if err != nil {
				cleanup()
				return "", nil, err
			}
		}
		return tmp, cleanup, nil
	})
	return r, nil
}

func readLimited(fsys fs.FS, name string) ([]byte, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxSealFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxSealFileSize {
		return nil, fmt.Errorf("%s är orimligt stor", name)
	}
	return data, nil
}

func verifyFS(fsys fs.FS, r *Report, opts VerifyOptions) error {
	manifest, err := readLimited(fsys, ManifestName)
	if err != nil {
		return fmt.Errorf("hittar inget läsbart %s, arkivet verkar inte vara förseglat: %w", ManifestName, err)
	}
	if isMultiManifest(manifest) {
		return verifyMultiFS(fsys, r, opts, manifest)
	}
	sig, err := readLimited(fsys, SignatureName)
	if err != nil {
		return fmt.Errorf("hittar ingen läsbar signatur (%s): %w", SignatureName, err)
	}

	trusted, err := trustedSet(opts.TrustedFingerprints)
	if err != nil {
		return err
	}

	pubKey, pubErr := readLimited(fsys, PublicKeyName)
	verifySignature(r, manifest, sig, pubKey, pubErr, trusted, opts)

	// Manifestet tolkas även om signaturen är ogiltig, så att rapporten kan
	// visa vad som skiljer. Resultatet godkänns ändå inte.
	m, legacy, err := parseAnyManifest(manifest)
	if err != nil {
		r.problem("manifestet kunde inte tolkas: %v", err)
		return nil
	}
	r.Manifest = m
	if legacy {
		r.warn("manifestet har det äldre formatet utan formatversion, metadata och tidszon")
	} else if r.SignerFingerprint != "" && m.SignerFingerprint != r.SignerFingerprint {
		r.problem("manifestet anger signeraren %s men signaturen är gjord med %s", m.SignerFingerprint, r.SignerFingerprint)
	}
	if !legacy && !r.SignedAt.IsZero() {
		if d := r.SignedAt.Sub(m.SealedAt); d > time.Hour || d < -time.Hour {
			r.warn("förseglingstiden i manifestet (%s) skiljer sig från signaturens tid (%s)",
				m.SealedAt.Format(time.RFC3339), r.SignedAt.Format(time.RFC3339))
		}
	}

	checkFiles(fsys, r, m)
	return nil
}

// trustedSet normaliserar de betrodda fingeravtrycken.
func trustedSet(fps []string) (map[string]bool, error) {
	trusted := map[string]bool{}
	for _, fp := range fps {
		n, err := NormalizeFingerprint(fp)
		if err != nil {
			return nil, err
		}
		trusted[n] = true
	}
	return trusted, nil
}

// verifyMultiFS verifierar ett arkiv med flera signerare (formatversion 2).
// Arkivet godkänns bara om varje signerare i manifestet har en giltig
// signatur och, om betrodda nycklar anges, är betrodd.
func verifyMultiFS(fsys fs.FS, r *Report, opts VerifyOptions, manifest []byte) error {
	trusted, err := trustedSet(opts.TrustedFingerprints)
	if err != nil {
		return err
	}
	m, err := ParseManifest(manifest)
	if err != nil {
		r.problem("manifestet kunde inte tolkas: %v", err)
		return nil
	}
	r.Manifest = m

	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	allValid := true
	for _, entry := range m.Signers {
		st, key := checkSigner(fsys, manifest, entry, opts.Keyring)
		sr := SignerReport{SignerStatus: st, Timestamp: TimestampMissing}
		if key != nil {
			for name := range key.Identities {
				sr.Identities = append(sr.Identities, name)
			}
			sort.Strings(sr.Identities)
		}
		who := fmt.Sprintf("%s (%s, %s)", entry.Name, entry.Role, entry.Fingerprint)
		switch st.State {
		case SignerPending:
			allValid = false
			r.problem("%s har inte signerat", who)
		case SignerInvalid:
			allValid = false
			r.problem("signaturen från %s är ogiltig: %s", who, st.Problem)
		case SignerSigned:
			if st.SignedAt.After(now().Add(5 * time.Minute)) {
				r.warn("signaturen från %s är daterad i framtiden (%s)", who, st.SignedAt.Format(time.RFC3339))
			}
			if !m.PreparedAt.IsZero() && st.SignedAt.Before(m.PreparedAt.Add(-time.Hour)) {
				r.warn("signaturen från %s (%s) är daterad före förberedelsen (%s)", who,
					st.SignedAt.Format(time.RFC3339), m.PreparedAt.Format(time.RFC3339))
			}
			switch {
			case len(trusted) > 0:
				sr.Trusted = trusted[entry.Fingerprint]
				if !sr.Trusted {
					r.problem("signeraren %s matchar inget av de betrodda fingeravtrycken", who)
				}
			case len(opts.Keyring) > 0:
				sr.Trusted = true
			}
		}
		r.Signers = append(r.Signers, sr)
	}
	r.SignatureValid = allValid && len(m.Signers) > 0
	if len(trusted) == 0 && len(opts.Keyring) == 0 {
		r.warn("inget betrott fingeravtryck eller nyckelring angavs. Signaturerna är bara kontrollerade mot arkivets egna nycklar i %s/, vilket inte bevisar vem som signerade. Jämför fingeravtrycken med nyckelkontrakten", KeysDir)
	}

	checkFiles(fsys, r, m)
	return nil
}

// verifySignature kontrollerar signaturen över manifestet. Nyckelns
// giltighet bedöms vid signaturens skapandetid, så att ett arkiv inte blir
// ogiltigt bara för att nyckeln har gått ut sedan dess. En nyckel som har
// återkallats som röjd underkänner alltid signaturen.
func verifySignature(r *Report, manifest, sig, pubKey []byte, pubErr error, trusted map[string]bool, opts VerifyOptions) {
	keyring := opts.Keyring
	if len(keyring) == 0 {
		if pubErr != nil {
			r.problem("arkivet saknar %s och ingen betrodd nyckel angavs: %v", PublicKeyName, pubErr)
			return
		}
		el, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(pubKey))
		if err != nil {
			r.problem("%s kunde inte läsas: %v", PublicKeyName, err)
			return
		}
		keyring = el
	}

	sigPacket, err := readSignaturePacket(sig)
	if err != nil {
		r.problem("signaturen kunde inte läsas: %v", err)
		return
	}
	r.SignedAt = sigPacket.CreationTime
	if sigPacket.SigType != packet.SigTypeBinary {
		r.warn("signaturen är inte av binär typ (0x00) utan 0x%02x", uint8(sigPacket.SigType))
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	if r.SignedAt.After(now().Add(5 * time.Minute)) {
		r.warn("signaturen är daterad i framtiden (%s)", r.SignedAt.Format(time.RFC3339))
	}

	body, err := dearmorSignature(sig)
	if err != nil {
		r.problem("signaturen kunde inte läsas: %v", err)
		return
	}
	cfg := &packet.Config{Time: func() time.Time { return sigPacket.CreationTime }}
	_, signer, err := openpgp.VerifyDetachedSignature(keyring, bytes.NewReader(manifest), bytes.NewReader(body), cfg)
	if signer != nil {
		r.SignerFingerprint = strings.ToUpper(hex.EncodeToString(signer.PrimaryKey.Fingerprint))
		for name := range signer.Identities {
			r.SignerIdentities = append(r.SignerIdentities, name)
		}
		sort.Strings(r.SignerIdentities)
	}
	switch {
	case err == nil:
		r.SignatureValid = true
	case errors.Is(err, pgperrors.ErrUnknownIssuer):
		if len(opts.Keyring) > 0 {
			r.problem("signaturen är inte gjord med någon av de betrodda nycklarna")
		} else {
			r.problem("signaturen är inte gjord med nyckeln i %s", PublicKeyName)
		}
	case errors.Is(err, pgperrors.ErrKeyRevoked):
		r.problem("signeringsnyckeln är återkallad (som röjd, eller före signeringen)")
	case errors.Is(err, pgperrors.ErrKeyExpired):
		r.problem("signeringsnyckeln hade gått ut när signaturen skapades")
	case errors.Is(err, pgperrors.ErrSignatureExpired):
		r.problem("signaturen hade gått ut")
	default:
		r.problem("signaturen är ogiltig, manifestet har ändrats efter signeringen: %v", err)
	}

	if r.SignerFingerprint == "" {
		return
	}
	switch {
	case len(trusted) > 0:
		r.Trusted = trusted[r.SignerFingerprint]
		if !r.Trusted {
			r.problem("signeraren %s matchar inget av de betrodda fingeravtrycken", r.SignerFingerprint)
		}
	case len(opts.Keyring) > 0:
		r.Trusted = true
	default:
		r.warn("inget betrott fingeravtryck eller nyckelring angavs. Signaturen är bara kontrollerad mot arkivets egen %s, vilket inte bevisar vem som signerade. Jämför fingeravtrycket %s med nyckelkontraktet", PublicKeyName, r.SignerFingerprint)
	}

	// Den medföljande nyckeln bör vara signerarens, även när en annan
	// nyckelring används.
	if len(opts.Keyring) > 0 && pubErr == nil {
		if el, err := openpgp.ReadArmoredKeyRing(bytes.NewReader(pubKey)); err == nil && len(el) > 0 {
			if fp := strings.ToUpper(hex.EncodeToString(el[0].PrimaryKey.Fingerprint)); fp != r.SignerFingerprint {
				r.warn("arkivets %s (%s) är inte signerarens nyckel", PublicKeyName, fp)
			}
		}
	}
}

func dearmorSignature(sig []byte) ([]byte, error) {
	block, err := armor.Decode(bytes.NewReader(sig))
	if err != nil {
		return nil, err
	}
	if block.Type != openpgp.SignatureType {
		return nil, fmt.Errorf("oväntad armor-typ %q", block.Type)
	}
	return io.ReadAll(block.Body)
}

func readSignaturePacket(sig []byte) (*packet.Signature, error) {
	body, err := dearmorSignature(sig)
	if err != nil {
		return nil, err
	}
	p, err := packet.Read(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	s, ok := p.(*packet.Signature)
	if !ok {
		return nil, errors.New("filen innehåller ingen signatur")
	}
	return s, nil
}

var legacyLineRe = regexp.MustCompile("^- `([^`]+)` \\(SHA-256: `([0-9a-f]{64})`\\)$")

// parseAnyManifest tolkar ett manifest i formatversion 1 eller i det äldre
// formatet (version 0) som docctl använde före formatversion 1.
func parseAnyManifest(data []byte) (*Manifest, bool, error) {
	if bytes.Contains(data, []byte("\n"+metadataFence+"\n")) || bytes.HasPrefix(data, []byte(metadataFence+"\n")) {
		m, err := ParseManifest(data)
		return m, false, err
	}
	m, err := parseLegacyManifest(data)
	return m, true, err
}

func parseLegacyManifest(data []byte) (*Manifest, error) {
	if bytes.Contains(data, []byte("\r")) {
		return nil, errors.New("manifestet innehåller CR-tecken (radslut har troligen konverterats, t.ex. av git)")
	}
	m := &Manifest{Metadata: map[string]string{}}
	seen := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		match := legacyLineRe.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		p := match[1]
		if !fs.ValidPath(p) || p == "." || strings.Contains(p, `\`) {
			return nil, fmt.Errorf("ogiltig sökväg i manifestet: %q", p)
		}
		if seen[p] {
			return nil, fmt.Errorf("sökvägen %q förekommer flera gånger i manifestet", p)
		}
		seen[p] = true
		m.Files = append(m.Files, FileEntry{Path: p, SHA256: match[2]})
	}
	if len(m.Files) == 0 {
		return nil, errors.New("okänt manifestformat")
	}
	return m, nil
}

// checkFiles jämför filerna i fsys med manifestet.
func checkFiles(fsys fs.FS, r *Report, m *Manifest) {
	multi := m.FormatVersion == FormatVersionMultiSigner
	onDisk := map[string]string{} // NFC-sökväg → namn i fsys
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			r.problem("kunde inte läsa %s: %v", p, err)
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == "." {
			return nil
		}
		if IsSystemFile(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel := norm.NFC.String(p)
		// Bara förseglingens egna filer står utanför manifestet: manifest,
		// signatur och tidsstämpel i roten, eller för flera signerare
		// signerarnas filer i signatures/. Allt annat, även rester av
		// temporära filer, måste finnas i manifestet.
		if multi {
			if isMultiSealPath(rel, m) {
				return nil
			}
		} else {
			switch rel {
			case ManifestName, SignatureName, TimestampName:
				return nil
			}
		}
		if d.Type()&fs.ModeSymlink != 0 {
			r.problem("arkivet innehåller en symbolisk länk: %s", rel)
			return nil
		}
		if !d.Type().IsRegular() {
			r.problem("arkivet innehåller en fil som inte är en vanlig fil: %s", rel)
			return nil
		}
		if _, dup := onDisk[rel]; dup {
			r.problem("arkivet innehåller flera filer som heter %s efter Unicode-normalisering", rel)
			return nil
		}
		onDisk[rel] = p
		return nil
	})
	if err != nil {
		r.problem("kunde inte gå igenom arkivet: %v", err)
	}

	inManifest := map[string]bool{}
	for _, f := range m.Files {
		rel := norm.NFC.String(f.Path)
		inManifest[rel] = true
		name, ok := onDisk[rel]
		if !ok {
			r.Missing = append(r.Missing, f.Path)
			continue
		}
		sum, err := hashFS(fsys, name)
		if err != nil {
			r.problem("kunde inte läsa %s: %v", f.Path, err)
			continue
		}
		if sum != f.SHA256 {
			r.Modified = append(r.Modified, f.Path)
			continue
		}
		r.FilesOK++
	}
	for rel := range onDisk {
		if !inManifest[rel] {
			r.Unexpected = append(r.Unexpected, rel)
		}
	}
	sort.Strings(r.Unexpected)
	if multi {
		for _, s := range m.Signers {
			if !inManifest[KeyPath(s.Fingerprint)] {
				r.problem("manifestet omfattar inte %s", KeyPath(s.Fingerprint))
			}
		}
	} else if !inManifest[PublicKeyName] {
		r.problem("manifestet omfattar inte %s", PublicKeyName)
	}
}

func hashFS(fsys fs.FS, name string) (string, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// materializeFunc gör filerna names (sökvägar med '/') tillgängliga på disk
// och returnerar mappen de ligger i och en funktion som städar upp.
type materializeFunc func(names []string) (string, func(), error)

// verifyTimestamps kontrollerar OpenTimestamps-bevisen med ots. Resultatet
// påverkar inte om arkivet godkänns, eftersom ots ofta behöver en
// Bitcoin-nod eller väntar på bekräftelse.
func verifyTimestamps(r *Report, opts VerifyOptions, fsys fs.FS, materialize materializeFunc) {
	if len(r.Signers) == 0 {
		var w string
		r.Timestamp, r.TimestampInfo, w = checkOTS(fsys, SignatureName, TimestampName, opts, materialize)
		if w != "" {
			r.warn("%s", w)
		}
		return
	}

	warned := map[string]bool{}
	for i := range r.Signers {
		s := &r.Signers[i]
		var w string
		s.Timestamp, s.TimestampInfo, w = checkOTS(fsys, SignaturePath(s.Fingerprint), SignatureTimestampPath(s.Fingerprint), opts, materialize)
		if w != "" && !warned[w] {
			warned[w] = true
			r.warn("%s (%s)", w, s.Name)
		}
	}
	// Den sammanlagda statusen är den sämsta, så att en saknad eller
	// misslyckad tidsstämpel inte döljs av de andra.
	rank := map[TimestampStatus]int{TimestampFailed: 0, TimestampMissing: 1, TimestampNotChecked: 2, TimestampVerified: 3}
	r.Timestamp = TimestampVerified
	for _, s := range r.Signers {
		if rank[s.Timestamp] < rank[r.Timestamp] {
			r.Timestamp = s.Timestamp
		}
	}
}

// checkOTS kontrollerar tidsstämpeln otsName för signaturen sigName i fsys.
// Den returnerar status, utdata från ots och en eventuell varning.
func checkOTS(fsys fs.FS, sigName, otsName string, opts VerifyOptions, materialize materializeFunc) (TimestampStatus, string, string) {
	if _, err := fs.Stat(fsys, otsName); err != nil {
		return TimestampMissing, "", ""
	}
	if !opts.OTS {
		return TimestampNotChecked, "", ""
	}
	if _, err := exec.LookPath("ots"); err != nil {
		return TimestampNotChecked, "", "arkivet har en OpenTimestamps-stämpel men programmet 'ots' saknas, så den kontrollerades inte"
	}
	dir, cleanup, err := materialize([]string{sigName, otsName})
	if err != nil {
		return TimestampNotChecked, "", fmt.Sprintf("tidsstämpeln kunde inte kontrolleras: %v", err)
	}
	defer cleanup()
	cmd := exec.Command("ots", "verify", filepath.FromSlash(otsName))
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	info := strings.TrimSpace(string(out))
	if err != nil {
		return TimestampFailed, info, fmt.Sprintf("tidsstämpeln kunde inte verifieras med ots: %s", info)
	}
	return TimestampVerified, info, ""
}
