package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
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
// manifestet, sorterade. Förseglingsfilerna utesluts bara i arkivroten.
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
		case manifestName, sigName, otsName:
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

// writeManifest skriver ATTESTATION.md med SHA-256 för alla filer.
func writeManifest(manifestPath, arkivDir string, files []string, sealedAt time.Time) (err error) {
	f, err := os.Create(manifestPath)
	if err != nil {
		return fmt.Errorf("kunde inte skapa manifestet %s: %w", manifestPath, err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("kunde inte stänga manifestet: %w", cerr)
		}
	}()

	header := "# Arkivmanifest\n\n" +
		fmt.Sprintf("**Förseglat:** %s\n\n", sealedAt.Format("2006-01-02 15:04:05")) +
		attestationText +
		"### Arkivinnehåll:\n"
	if _, err := f.WriteString(header); err != nil {
		return fmt.Errorf("kunde inte skriva manifestet: %w", err)
	}

	for _, file := range files {
		relPath, err := filepath.Rel(arkivDir, file)
		if err != nil {
			return fmt.Errorf("kunde inte beräkna relativ sökväg för %s: %w", file, err)
		}
		hashStr, err := HashFile(file)
		if err != nil {
			return fmt.Errorf("kunde inte hasha %s: %w", relPath, err)
		}
		line := fmt.Sprintf("- `%s` (SHA-256: `%s`)\n", filepath.ToSlash(relPath), hashStr)
		if _, err := f.WriteString(line); err != nil {
			return fmt.Errorf("kunde inte skriva manifestet: %w", err)
		}
	}
	return nil
}

func DoSeal(kallorPath string, entity *openpgp.Entity, force bool) (err error) {
	kallorDir, err := filepath.Abs(kallorPath)
	if err != nil {
		return fmt.Errorf("ogiltig sökväg %s: %w", kallorPath, err)
	}
	motesDir := filepath.Dir(kallorDir)
	arkivDir := filepath.Join(motesDir, "arkiv")
	manifestPath := filepath.Join(arkivDir, manifestName)
	sigPath := filepath.Join(arkivDir, sigName)
	otsPath := filepath.Join(arkivDir, otsName)
	pubKeyPath := filepath.Join(arkivDir, "PUBLIC_KEY.asc")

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

	// En tidsstämpel från en tidigare försegling hör till den gamla
	// signaturen och får inte hamna i det nya manifestet eller ZIP-arkivet.
	if err := os.Remove(otsPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("kunde inte ta bort gammal tidsstämpel: %w", err)
	}

	fmt.Println("   -> Exporterar signeringsnyckel (Public Key)...")

	if _, err := os.Stat(pubKeyPath); !os.IsNotExist(err) {
		err = os.Remove(pubKeyPath)
		if err != nil {
			return fmt.Errorf("could not remove public key: %w", err)
		}
	}

	{
		f, err := os.Create(pubKeyPath)
		if err != nil {
			return fmt.Errorf("could not create public key file: %w", err)
		}
		w, err := armor.Encode(f, "PGP PUBLIC KEY BLOCK", nil)
		if err != nil {
			_ = f.Close()
			return fmt.Errorf("could not create armor writer: %w", err)
		}
		if err := entity.Serialize(w); err != nil {
			_ = w.Close()
			_ = f.Close()
			return fmt.Errorf("could not export public key: %w", err)
		}
		if err := w.Close(); err != nil {
			_ = f.Close()
			return fmt.Errorf("could not finish public key: %w", err)
		}
		if err := f.Close(); err != nil {
			return fmt.Errorf("could not write public key: %w", err)
		}
	}

	files, err := collectArchiveFiles(arkivDir)
	if err != nil {
		return err
	}

	if err := writeManifest(manifestPath, arkivDir, files, time.Now()); err != nil {
		return err
	}

	if _, err := os.Stat(sigPath); !os.IsNotExist(err) {
		err = os.Remove(sigPath)
		if err != nil {
			return fmt.Errorf("could not remove sig file: %w", err)
		}
	}

	{
		sigFile, err := os.Create(sigPath)
		if err != nil {
			return fmt.Errorf("could not create signature file: %w", err)
		}
		manifest, err := os.Open(manifestPath)
		if err != nil {
			_ = sigFile.Close()
			return fmt.Errorf("could not open manifest: %w", err)
		}
		if err := openpgp.ArmoredDetachSign(sigFile, entity, manifest, nil); err != nil {
			_ = manifest.Close()
			_ = sigFile.Close()
			return fmt.Errorf("could not sign manifest: %w", err)
		}
		_ = manifest.Close()
		if err := sigFile.Close(); err != nil {
			return fmt.Errorf("could not write signature file: %w", err)
		}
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
