package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Holatae/docctl/pkg/seal"
)

// FindProjRoot letar uppåt från start efter en mapp som innehåller .tooling.
// Returnerar "" om ingen hittas.
func FindProjRoot(start string) string { return findProjRoot(start) }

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

// SealOptions styr DoSeal och DoSealDir.
type SealOptions struct {
	// Force tillåter omförsegling av ett redan förseglat arkiv.
	Force bool
	// ZIP och OTS går före inställningarna i .tooling/config.yaml.
	// nil betyder att konfigurationen (eller standardvärdet) används.
	ZIP *bool
	OTS *bool
	// Log tar emot förloppsmeddelanden. nil betyder inga meddelanden.
	Log io.Writer
}

// DoSeal förseglar arkiv-mappen bredvid kallorPath i ett docctl-arbetsutrymme.
func DoSeal(kallorPath string, signer seal.Signer, opts SealOptions) error {
	kallorDir, err := filepath.Abs(kallorPath)
	if err != nil {
		return fmt.Errorf("ogiltig sökväg %s: %w", kallorPath, err)
	}
	motesDir := filepath.Dir(kallorDir)
	arkivDir := filepath.Join(motesDir, "arkiv")
	if _, err := os.Stat(arkivDir); os.IsNotExist(err) {
		return fmt.Errorf("❌ Hittar inte arkiv-mappen! Kör 'build' först.")
	}
	zipPath := filepath.Join(motesDir, filepath.Base(motesDir)+"_Arkivpaket.zip")
	return sealArchive(arkivDir, zipPath, signer, opts)
}

// DoSealDir förseglar en godtycklig mapp, även utanför ett
// docctl-arbetsutrymme. ZIP-arkivet hamnar bredvid mappen och döps efter
// den, eller efter föräldermappen om mappen heter "arkiv".
func DoSealDir(dir string, signer seal.Signer, opts SealOptions) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("ogiltig sökväg %s: %w", dir, err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return fmt.Errorf("❌ Hittar inte mappen %s: %w", dir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("❌ %s är inte en mapp", dir)
	}
	name := filepath.Base(abs)
	if name == "arkiv" {
		name = filepath.Base(filepath.Dir(abs))
	}
	zipPath := filepath.Join(filepath.Dir(abs), name+"_Arkivpaket.zip")
	return sealArchive(abs, zipPath, signer, opts)
}

func sealArchive(arkivDir, zipPath string, signer seal.Signer, opts SealOptions) error {
	// Läs konfigurationen en gång. Utanför ett docctl-arbetsutrymme används
	// standardinställningar i minnet, och ingenting skrivs till disk.
	cfg := DefaultConfig()
	projRoot := findProjRoot(arkivDir)
	if projRoot != "" {
		var err error
		cfg, err = LoadConfig(projRoot)
		if err != nil {
			return err
		}
	}
	useZIP := cfg.Settings.CreateZIP
	if opts.ZIP != nil {
		useZIP = *opts.ZIP
	}
	useOTS := cfg.Settings.UseOpenTimeStamps
	if opts.OTS != nil {
		useOTS = *opts.OTS
	}

	sealOpts := seal.Options{
		Force:     opts.Force,
		OTS:       useOTS,
		Log:       opts.Log,
		Generator: "docctl " + Version(),
		Metadata:  orgMetadata(cfg, projRoot, arkivDir),
	}
	if useZIP {
		sealOpts.ZIPPath = zipPath
	}

	_, err := seal.Seal(arkivDir, signer, sealOpts)
	switch {
	case errors.Is(err, seal.ErrAlreadySealed):
		return fmt.Errorf("❌ AVSLAGET: Arkivet är redan förseglat! Kör med --force.")
	case errors.Is(err, seal.ErrEmpty):
		return fmt.Errorf("❌ Arkivet är tomt, det finns inget att försegla. Kör 'build' först.")
	case err != nil:
		return fmt.Errorf("❌ %w", err)
	}
	return nil
}

// orgMetadata returnerar föreningens namn och organisationsnummer för ett
// arkiv i arbetsutrymmet projRoot. Föreningen är den första mappen under
// projRoot. Utanför ett arbetsutrymme, eller om mappen inte är en känd
// förening, returneras inga fält.
func orgMetadata(cfg Config, projRoot, arkivDir string) []seal.MetadataField {
	if projRoot == "" {
		return nil
	}
	rel, err := filepath.Rel(projRoot, arkivDir)
	if err != nil {
		return nil
	}
	orgID, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
	org, ok := cfg.Foreningar[orgID]
	if !ok {
		return nil
	}
	return []seal.MetadataField{
		{Key: "organization-id", Value: orgID},
		{Key: "organization", Value: org.Name},
		{Key: "organization-number", Value: org.OrgNummer},
	}
}
