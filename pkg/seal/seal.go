// Package seal förseglar en mapp med filer: den räknar ut SHA-256 för varje
// fil, skriver ett manifest (ATTESTATION.md), signerar manifestet med OpenPGP
// och kan valfritt tidsstämpla signaturen med OpenTimestamps och paketera
// allt i ett ZIP-arkiv.
//
// Manifestet innehåller ett maskinläsbart metadatablock och en filförteckning
// i sha256sum-format. Formatet beskrivs i docs/manifest-format.md och kan
// tolkas med ParseManifest.
//
// Paketet är fristående från docctl:s mappstruktur och konfiguration och
// skriver ingenting till stdout. Förlopp kan loggas via Options.Log.
package seal

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Filnamn i arkivroten som tillhör själva förseglingen.
const (
	ManifestName  = "ATTESTATION.md"
	SignatureName = "ATTESTATION.md.sig"
	TimestampName = "ATTESTATION.md.sig.ots"
	PublicKeyName = "PUBLIC_KEY.asc"

	// tempPrefix används för temporära filer under förseglingen.
	tempPrefix = ".docctl-seal-"
)

var (
	// ErrAlreadySealed returneras när mappen redan har en signatur och
	// Options.Force inte är satt.
	ErrAlreadySealed = errors.New("arkivet är redan förseglat")
	// ErrEmpty returneras när mappen saknar filer att försegla.
	ErrEmpty = errors.New("arkivet är tomt, det finns inget att försegla")
)

// Texts är de mänskligt läsbara texterna i manifestet. De påverkar inte den
// maskinläsbara delen.
type Texts struct {
	Title       string
	Attestation string
	// MultiAttestation är intygandet i ett manifest med flera signerare
	// (formatversion 2). Tomt betyder Attestation.
	MultiAttestation string
	Metadata         string
	// Signers är rubriken för signerarlistan. Tomt betyder "Signers".
	Signers  string
	Contents string
}

// SwedishTexts är standardtexterna.
var SwedishTexts = Texts{
	Title:            "Arkivmanifest",
	Attestation:      "Undertecknad intygar härmed att nedanstående filer\nutgör det formellt justerade och godkända dokumentet.",
	MultiAttestation: "Undertecknade intygar härmed att nedanstående filer\nutgör det formellt justerade och godkända dokumentet.",
	Metadata:         "Metadata",
	Signers:          "Signerare",
	Contents:         "Arkivinnehåll (SHA-256)",
}

// EnglishTexts är engelska texter för manifestet.
var EnglishTexts = Texts{
	Title:            "Archive manifest",
	Attestation:      "The undersigned hereby certifies that the files listed below\nconstitute the formally approved document.",
	MultiAttestation: "The undersigned hereby certify that the files listed below\nconstitute the formally approved document.",
	Metadata:         "Metadata",
	Signers:          "Signers",
	Contents:         "Archive contents (SHA-256)",
}

// Options styr förseglingen. Nollvärdet förseglar utan tidsstämpel och ZIP.
type Options struct {
	// Force tillåter omförsegling av en mapp som redan är förseglad.
	Force bool
	// OTS tidsstämplar signaturen med OpenTimestamps om programmet ots finns.
	OTS bool
	// ZIPPath är sökvägen till ett ZIP-arkiv som skapas efter förseglingen.
	// Tomt betyder inget ZIP. Sökvägen får inte ligga i den förseglade mappen.
	ZIPPath string
	// Exclude utesluter filer och mappar (relativ sökväg med '/') från
	// manifestet, utöver förseglingsfilerna och systemfiler som .DS_Store.
	Exclude func(rel string) bool
	// Now ger förseglingstiden. nil betyder time.Now.
	Now func() time.Time
	// Texts är manifestets texter. nil betyder SwedishTexts.
	Texts *Texts
	// Generator skrivs i manifestet som programmet som förseglade, t.ex.
	// "docctl v1.2.0". Tomt betyder att fältet utelämnas.
	Generator string
	// Metadata är extra fält i manifestets metadatablock, t.ex. förening
	// och organisationsnummer. Fält med tomt värde utelämnas.
	Metadata []MetadataField
	// Log tar emot förloppsmeddelanden. nil betyder inga meddelanden.
	Log io.Writer
}

// FileEntry är en fil i manifestet.
type FileEntry struct {
	// Path är sökvägen relativt den förseglade mappen, med '/'.
	Path string
	// SHA256 är filens SHA-256 som hex med gemener.
	SHA256 string
}

// Result beskriver en genomförd försegling.
type Result struct {
	// Dir är den förseglade mappens absoluta sökväg.
	Dir string
	// SealedAt är tiden som står i manifestet.
	SealedAt time.Time
	// Fingerprint är signerarens fullständiga fingeravtryck.
	Fingerprint string
	// Files är manifestets innehåll, sorterat på sökväg.
	Files []FileEntry
	// Timestamped är sant om en OpenTimestamps-fil skapades.
	Timestamped bool
	// ZIPPath är sökvägen till det skapade ZIP-arkivet, eller tomt.
	ZIPPath string
	// Warnings innehåller problem som inte stoppade förseglingen, t.ex. att
	// ots saknas.
	Warnings []string
}

// Seal förseglar alla filer i dir. Manifest, signatur och publik nyckel
// förbereds i minnet och ersätter de gamla filerna först när allt har
// lyckats, så att ett fel aldrig lämnar ett tidigare förseglat arkiv utan
// giltig signatur.
//
// Misslyckas ZIP-paketeringen returneras både ett Result och ett fel:
// förseglingen är då klar men paketet saknas.
func Seal(dir string, signer Signer, opts Options) (*Result, error) {
	if signer == nil {
		return nil, errors.New("ingen signeringsnyckel angiven")
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("ogiltig sökväg: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("hittar inte mappen som ska förseglas: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s är inte en mapp", dir)
	}

	sigPath := filepath.Join(dir, SignatureName)
	if _, err := os.Stat(sigPath); err == nil && !opts.Force {
		return nil, ErrAlreadySealed
	}

	// En mapp som är förberedd för flera signerare har nycklar och
	// signaturer i egna mappar. De hör till den förberedelsen och ska inte
	// förseglas som vanliga filer, utan tas bort när förseglingen ersätter
	// den.
	exclude := opts.Exclude
	multiPrepared := false
	if data, err := os.ReadFile(filepath.Join(dir, ManifestName)); err == nil && isMultiManifest(data) {
		if !opts.Force {
			return nil, fmt.Errorf("%w: mappen är förberedd för signering med flera personer", ErrAlreadySealed)
		}
		multiPrepared = true
		exclude = multiExclude(opts.Exclude, true)
	}

	zipPath := ""
	if opts.ZIPPath != "" {
		zipPath, err = filepath.Abs(opts.ZIPPath)
		if err != nil {
			return nil, fmt.Errorf("ogiltig sökväg för ZIP: %w", err)
		}
		if rel, err := filepath.Rel(dir, zipPath); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, errors.New("ZIP-arkivet får inte ligga i mappen som förseglas")
		}
	}

	texts := SwedishTexts
	if opts.Texts != nil {
		texts = *opts.Texts
	}
	now := time.Now
	if opts.Now != nil {
		now = opts.Now
	}
	logf := func(format string, args ...any) {
		if opts.Log != nil {
			_, _ = fmt.Fprintf(opts.Log, format+"\n", args...)
		}
	}

	logf("🔒 Förseglar arkivet...")

	files, err := collectFiles(dir, exclude)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, ErrEmpty
	}

	logf("   -> Exporterar signeringsnyckel (Public Key)...")
	pubKey, err := signer.PublicKey()
	if err != nil {
		return nil, err
	}

	entries := []FileEntry{{PublicKeyName, hashBytes(pubKey)}}
	for _, f := range files {
		sum, err := HashFile(f.disk)
		if err != nil {
			return nil, fmt.Errorf("kunde inte hasha %s: %w", f.Path, err)
		}
		entries = append(entries, FileEntry{f.Path, sum})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })

	res := &Result{
		Dir:         dir,
		SealedAt:    now().Truncate(time.Second),
		Fingerprint: strings.ToUpper(signer.Fingerprint()),
		Files:       entries,
	}

	manifest, err := buildManifest(entries, res.SealedAt, opts.Generator, res.Fingerprint, opts.Metadata, texts)
	if err != nil {
		return nil, err
	}
	sig, err := signer.SignDetached(manifest)
	if err != nil {
		return nil, err
	}

	// Allt är förberett. Signaturen byts sist så att den aldrig pekar på ett
	// manifest som inte är färdigskrivet.
	if err := replaceFiles(dir, []namedData{
		{PublicKeyName, pubKey},
		{ManifestName, manifest},
		{SignatureName, sig},
	}); err != nil {
		return nil, err
	}

	if multiPrepared {
		for _, name := range []string{SignaturesDir, KeysDir} {
			if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
				return nil, fmt.Errorf("kunde inte ta bort %s från den tidigare förberedelsen: %w", name, err)
			}
		}
	}

	// En tidsstämpel från en tidigare försegling hör till den gamla
	// signaturen och får inte ligga kvar.
	otsPath := filepath.Join(dir, TimestampName)
	if err := os.Remove(otsPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("kunde inte ta bort gammal tidsstämpel: %w", err)
	}

	// OpenTimestamps körs före ZIP så att .ots-filen kommer med i paketet.
	if opts.OTS {
		logf("   -> Söker efter OpenTimestamps för oantastligt tidsbevis...")
		if _, err := exec.LookPath("ots"); err != nil {
			res.Warnings = append(res.Warnings, "programmet 'ots' (opentimestamps-client) saknas, ingen tidsstämpel skapades")
			logf("   💡 Tips: Installera 'opentimestamps-client' för att få gratis, kryptografiska tidsstämplar!")
		} else {
			logf("   -> 'ots' hittades! Tidsstämplar manifestet mot Bitcoin-nätverket...")
			if err := runOTS(sigPath); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("OpenTimestamps misslyckades: %v", err))
				logf("   ⚠️ OpenTimestamps misslyckades, hoppar över tidsstämpel: %v", err)
			} else {
				res.Timestamped = true
				logf("   ✅ Tidsstämpel skapad (.ots-fil sparad i arkivet).")
			}
		}
	}

	if zipPath != "" {
		logf("   -> Paketerar AIP (Archival Information Package)...")
		zipFiles := append([]fileRef{}, files...)
		for _, name := range []string{PublicKeyName, ManifestName, SignatureName, TimestampName} {
			if name == TimestampName && !res.Timestamped {
				continue
			}
			zipFiles = append(zipFiles, fileRef{Path: name, disk: filepath.Join(dir, name)})
		}
		sort.Slice(zipFiles, func(i, j int) bool { return zipFiles[i].Path < zipFiles[j].Path })
		if err := writeZip(zipFiles, zipPath); err != nil {
			return res, fmt.Errorf("arkivet förseglades men ZIP-paketet kunde inte skapas: %w", err)
		}
		res.ZIPPath = zipPath
		logf("   -> ZIP sparad som: %s", filepath.Base(zipPath))
	}

	logf("✅ Arkivet är låst och signerat.")
	return res, nil
}

func runOTS(sigPath string) error {
	cmd := exec.Command("ots", "stamp", sigPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

type namedData struct {
	name string
	data []byte
}

// replaceFiles skriver alla filer till temporära filer i dir och byter sedan
// plats på dem med os.Rename i den ordning de anges. Går något fel innan
// bytet tas de temporära filerna bort och mappen lämnas orörd.
func replaceFiles(dir string, files []namedData) (err error) {
	temps := make([]string, 0, len(files))
	defer func() {
		if err != nil {
			for _, t := range temps {
				_ = os.Remove(t)
			}
		}
	}()

	for _, nf := range files {
		f, err := os.CreateTemp(dir, tempPrefix+"*")
		if err != nil {
			return fmt.Errorf("kunde inte skapa temporär fil för %s: %w", nf.name, err)
		}
		temps = append(temps, f.Name())
		if _, err := f.Write(nf.data); err != nil {
			_ = f.Close()
			return fmt.Errorf("kunde inte skriva %s: %w", nf.name, err)
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return fmt.Errorf("kunde inte skriva %s till disk: %w", nf.name, err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("kunde inte stänga %s: %w", nf.name, err)
		}
		if err := os.Chmod(f.Name(), 0o644); err != nil {
			return fmt.Errorf("kunde inte sätta rättigheter på %s: %w", nf.name, err)
		}
	}

	for i, nf := range files {
		if err := os.Rename(temps[i], filepath.Join(dir, nf.name)); err != nil {
			return fmt.Errorf("kunde inte ersätta %s: %w", nf.name, err)
		}
	}
	syncDir(dir)
	return nil
}

// syncDir försöker skriva mappens metadata (nya namn) till disk. Det stöds
// inte på alla plattformar, så fel ignoreras.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
