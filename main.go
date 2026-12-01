package main

import (
	"docctl/internal/app"
	"docctl/internal/assets"
	"docctl/internal/keys"
	"docctl/internal/tui"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// ============================================
// CLI KOMMANDON
// ============================================
var (
	forceBuild bool
	forceSeal  bool
)

var rootCmd = &cobra.Command{
	Use:           "docctl",
	SilenceUsage:  true,
	SilenceErrors: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return tui.StartTUI()
	},
}

var buildCmd = &cobra.Command{
	Use:     "build [sökväg-till-källor]",
	Short:   "Bygger PDF/HTML/DOCX från källorna i en källor-mapp",
	Example: "docctl build MIFF/Årsakter/2025/styrelsen/2025-05-05/källor",
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return app.DoBuild(args[0], forceBuild)
	},
}

var sealCmd = &cobra.Command{
	Use:   "seal [sökväg-till-källor]",
	Short: "Förseglar ett byggt arkiv",
	Long: `Förseglar ett byggt arkiv med en signeringsnyckel.

PIN-koden frågas efter interaktivt. För automatisering kan den i stället
läsas från en fil (--pin-file) eller från miljövariabeln ` + pinEnvVar + `.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		keyFile, _ := cmd.Flags().GetString("key-file")
		pinFlag, _ := cmd.Flags().GetString("pin")
		pinFile, _ := cmd.Flags().GetString("pin-file")
		pin, err := resolvePIN(pinSource{
			flag:    pinFlag,
			flagSet: cmd.Flags().Changed("pin"),
			file:    pinFile,
			env:     os.Getenv(pinEnvVar),
			prompt:  terminalPrompt(),
			warn:    os.Stderr,
		})
		if err != nil {
			return fmt.Errorf("❌ %w", err)
		}
		entity, err := keys.LoadAndUnlock(keyFile, pin)
		if err != nil {
			return fmt.Errorf("❌ Kunde inte ladda nyckel: %w", err)
		}
		return app.DoSeal(args[0], entity, forceSeal)
	},
}

var orgCmd = &cobra.Command{
	Use:   "org",
	Short: "Hanterar föreningar",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var orgAddCmd = &cobra.Command{
	Use:     "add [kortnamn] [namn] [organisationsnummer]",
	Short:   "Lägger till en ny förening",
	Example: "docctl org add TestOrg \"Test Organization\" 802000-1234",
	Args:    cobra.ExactArgs(3),
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		return app.CreateOrganization(cwd, args[0], args[1], args[2])
	},
}

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initierar ett nytt arbetsutrymme i aktuell mapp",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		toolingDir := filepath.Join(cwd, ".tooling")
		if err := app.FirstTimeRun(toolingDir, cwd, assets.Files); err != nil {
			return fmt.Errorf("kunde inte initiera arbetsutrymmet: %w", err)
		}
		return nil
	},
}

var updateTemplatesCmd = &cobra.Command{
	Use:   "update-templates",
	Short: "Skriver över alla inbyggda standardmallar i .tooling/mallar",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		if err := app.UpdateTemplates(cwd, assets.Files); err != nil {
			return fmt.Errorf("fel vid uppdatering av mallar: %w", err)
		}
		fmt.Println("✅ Alla standardmallar har uppdaterats och skrivits över framgångsrikt!")
		return nil
	},
}

func main() {
	sealCmd.Flags().StringP("key-file", "k", "", "Sökväg till krypterad nyckelfil (.asc)")
	sealCmd.Flags().String("pin-file", "", "Fil som innehåller PIN-koden (för automatisering, bör ha rättigheterna 600)")
	sealCmd.Flags().StringP("pin", "p", "", "Föråldrad och osäker: PIN-koden syns i skalhistoriken och processlistan")
	_ = sealCmd.MarkFlagRequired("key-file")
	buildCmd.Flags().BoolVarP(&forceBuild, "force", "f", false, "Tvinga ombyggnad")
	sealCmd.Flags().BoolVarP(&forceSeal, "force", "f", false, "Tvinga omförsegling")

	// Init behövs inte längre via argument nu när TUI ritar upp miljön så bra,
	// men vi behåller rootCmd för gränssnittet.
	orgCmd.AddCommand(orgAddCmd)
	rootCmd.AddCommand(buildCmd, sealCmd, initCmd, orgCmd, updateTemplatesCmd)
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Fel:", err)
		os.Exit(1)
	}
}
