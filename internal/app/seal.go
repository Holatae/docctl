package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
)

// Filnamn i arkivroten som tillhör själva förseglingen och därför aldrig
// ska ingå i manifestet.
const (
	manifestName = "ATTESTATION.md"
	sigName      = "ATTESTATION.md.sig"
	otsName      = "ATTESTATION.md.sig.ots"
	pubKeyName   = "PUBLIC_KEY.asc"

	// sealTempPrefix används för temporära filer under förseglingen.
	sealTempPrefix = ".docctl-seal-"
)

// attestationText är intygandet som hamnar i varje signerat manifest.
const attestationText = "Undertecknad intygar härmed att nedanstående filer\nutgör det formellt justerade och godkända dokumentet.\n\n"

// findProjRoot letar uppåt från start efter en mapp som innehåller .tooling.
// Returnerar "" om ingen hittas.
func findProjRoot(start string) string {
	curr := start
	for {
		if _, err := os.Stat(filepath.Join(curr, ".tooling")); err == nil {
			return curr
		}
		parent := filepath.Dir(curr)
		if parent == curr {
			return ""
		}
		curr = parent
	}
}

// collectArchiveFiles returnerar alla filer i arkivDir som ska ingå i
// manifestet, sorterade. Förseglingsfilerna och PUBLIC_KEY.asc utesluts bara
// i arkivroten (den publika nyckeln läggs till separat av buildManifest).
// Fel vid läsning avbryter insamlingen så att inga filer utelämnas tyst.
func collectArchiveFiles(arkivDir string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(arkivDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("kunde inte läsa %s: %w", path, err)
		}
		if d.IsDir() {
			return nil
		}
		relPath, err := filepath.Rel(arkivDir, path)
		if err != nil {
			return fmt.Errorf("kunde inte beräkna relativ sökväg för %s: %w", path, err)
		}
		switch relPath {
		case manifestName, sigName, otsName, pubKeyName:
			return nil
		}
		if relPath == d.Name() && strings.HasPrefix(d.Name(), sealTempPrefix) {
			return nil
		}
		if isSystemFile(d.Name()) {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("❌ Arkivet innehåller en symbolisk länk (%s). Ersätt den med en riktig fil innan försegling", relPath)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("❌ Arkivet innehåller en fil som inte är en vanlig fil (%s)", relPath)
		}
		files = append(files, path)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

// buildManifest returnerar innehållet i ATTESTATION.md med SHA-256 för alla
// filer i files samt för den publika nyckeln pubKey, sorterat på sökväg.
func buildManifest(arkivDir string, files []string, pubKey []byte, sealedAt time.Time) ([]byte, error) {
	type entry struct{ path, hash string }
	entries := []entry{{pubKeyName, hashBytes(pubKey)}}
	for _, file := range files {
		relPath, err := filepath.Rel(arkivDir, file)
		if err != nil {
			return nil, fmt.Errorf("kunde inte beräkna relativ sökväg för %s: %w", file, err)
		}
		hashStr, err := HashFile(file)
		if err != nil {
			return nil, fmt.Errorf("kunde inte hasha %s: %w", relPath, err)
		}
		entries = append(entries, entry{filepath.ToSlash(relPath), hashStr})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].path < entries[j].path })

	var b bytes.Buffer
	b.WriteString("# Arkivmanifest\n\n")
	fmt.Fprintf(&b, "**Förseglat:** %s\n\n", sealedAt.Format("2006-01-02 15:04:05"))
	b.WriteString(attestationText)
	b.WriteString("### Arkivinnehåll:\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "- `%s` (SHA-256: `%s`)\n", e.path, e.hash)
	}
	return b.Bytes(), nil
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// armoredPublicKey returnerar den publika delen av entity i ASCII-armor.
func armoredPublicKey(entity *openpgp.Entity) ([]byte, error) {
	var b bytes.Buffer
	w, err := armor.Encode(&b, "PGP PUBLIC KEY BLOCK", nil)
	if err != nil {
		return nil, fmt.Errorf("kunde inte skapa armor-writer: %w", err)
	}
	if err := entity.Serialize(w); err != nil {
		return nil, fmt.Errorf("kunde inte exportera publik nyckel: %w", err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("kunde inte avsluta publik nyckel: %w", err)
	}
	return b.Bytes(), nil
}

type sealFile struct {
	name string
	data []byte
}

// replaceSealFiles skriver alla filer till temporära filer i arkivDir och
// byter sedan plats på dem med os.Rename i den ordning de anges. Går något
// fel innan bytet tas de temporära filerna bort och arkivet lämnas orört.
func replaceSealFiles(arkivDir string, files []sealFile) (err error) {
	temps := make([]string, 0, len(files))
	defer func() {
		if err != nil {
			for _, t := range temps {
				_ = os.Remove(t)
			}
		}
	}()

	for _, sf := range files {
		f, err := os.CreateTemp(arkivDir, sealTempPrefix+"*")
		if err != nil {
			return fmt.Errorf("kunde inte skapa temporär fil för %s: %w", sf.name, err)
		}
		temps = append(temps, f.Name())
		if _, err := f.Write(sf.data); err != nil {
			_ = f.Close()
			return fmt.Errorf("kunde inte skriva %s: %w", sf.name, err)
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return fmt.Errorf("kunde inte skriva %s till disk: %w", sf.name, err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("kunde inte stänga %s: %w", sf.name, err)
		}
		if err := os.Chmod(f.Name(), 0o644); err != nil {
			return fmt.Errorf("kunde inte sätta rättigheter på %s: %w", sf.name, err)
		}
	}

	for i, sf := range files {
		if err := os.Rename(temps[i], filepath.Join(arkivDir, sf.name)); err != nil {
			return fmt.Errorf("kunde inte ersätta %s: %w", sf.name, err)
		}
	}
	syncDir(arkivDir)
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

// DoSeal förseglar arkivet bredvid kallorPath. Manifest, signatur och publik
// nyckel förbereds i minnet och ersätter de gamla filerna först när allt har
// lyckats, så att ett fel aldrig lämnar ett tidigare förseglat arkiv utan
// giltig signatur.
func DoSeal(kallorPath string, entity *openpgp.Entity, force bool) (err error) {
	kallorDir, err := filepath.Abs(kallorPath)
	if err != nil {
		return fmt.Errorf("ogiltig sökväg %s: %w", kallorPath, err)
	}
	motesDir := filepath.Dir(kallorDir)
	arkivDir := filepath.Join(motesDir, "arkiv")
	sigPath := filepath.Join(arkivDir, sigName)
	otsPath := filepath.Join(arkivDir, otsName)

	if _, err := os.Stat(arkivDir); os.IsNotExist(err) {
		return fmt.Errorf("❌ Hittar inte arkiv-mappen! Kör 'build' först.")
	}

	if _, err := os.Stat(sigPath); err == nil && !force {
		return fmt.Errorf("❌ AVSLAGET: Arkivet är redan förseglat! Kör med --force.")
	}

	// Läs konfigurationen en gång. Utanför ett docctl-arbetsutrymme används
	// standardinställningar i minnet, och ingenting skrivs till disk.
	cfg := DefaultConfig()
	if projRoot := findProjRoot(kallorDir); projRoot != "" {
		cfg, err = LoadConfig(projRoot)
		if err != nil {
			return err
		}
	}

	fmt.Println("🔒 Förseglar arkivet...")

	files, err := collectArchiveFiles(arkivDir)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("❌ Arkivet är tomt, det finns inget att försegla. Kör 'build' först.")
	}

	fmt.Println("   -> Exporterar signeringsnyckel (Public Key)...")
	pubKey, err := armoredPublicKey(entity)
	if err != nil {
		return err
	}

	manifest, err := buildManifest(arkivDir, files, pubKey, time.Now())
	if err != nil {
		return err
	}

	var sig bytes.Buffer
	if err := openpgp.ArmoredDetachSign(&sig, entity, bytes.NewReader(manifest), nil); err != nil {
		return fmt.Errorf("kunde inte signera manifestet: %w", err)
	}

	// Allt är förberett. Signaturen byts sist så att den aldrig pekar på ett
	// manifest som inte är färdigskrivet.
	if err := replaceSealFiles(arkivDir, []sealFile{
		{pubKeyName, pubKey},
		{manifestName, manifest},
		{sigName, sig.Bytes()},
	}); err != nil {
		return err
	}

	// En tidsstämpel från en tidigare försegling hör till den gamla
	// signaturen och får inte hamna i ZIP-arkivet.
	if err := os.Remove(otsPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("kunde inte ta bort gammal tidsstämpel: %w", err)
	}

	// OpenTimestamps körs före ZIP så att .ots-filen kommer med i arkivpaketet.
	if cfg.Settings.UseOpenTimeStamps {
		fmt.Println("   -> Söker efter OpenTimestamps för oantastligt tidsbevis...")

		if _, errOTS := exec.LookPath("ots"); errOTS == nil {
			fmt.Println("   -> 'ots' hittades! Tidsstämplar manifestet mot Bitcoin-nätverket...")
			if err := RunCmd("ots", "stamp", sigPath); err != nil {
				fmt.Println("   ⚠️ OpenTimestamps misslyckades, hoppar över tidsstämpel:", err)
			} else {
				fmt.Println("   ✅ Tidsstämpel skapad (.ots-fil sparad i arkivet).")
			}
		} else {
			fmt.Println("   💡 Tips: Installera 'opentimestamps-client' för att få gratis, kryptografiska tidsstämplar!")
		}
	}

	if cfg.Settings.CreateZIP {
		fmt.Println("   -> Paketerar AIP (Archival Information Package)...")
		zipName := filepath.Base(motesDir) + "_Arkivpaket.zip"
		zipPath := filepath.Join(motesDir, zipName)
		if err := CreateZipArchive(arkivDir, zipPath); err != nil {
			fmt.Println("❌ Misslyckades med att skapa ZIP:", err)
		} else {
			fmt.Println("   -> ZIP sparad som:", zipName)
		}
	}

	fmt.Println("✅ Arkivet är låst och GPG-signerat.")

	return nil
}
