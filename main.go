package main

import (
	"bytes"
	"fmt"
	"github.com/Holatae/docctl/internal/app"
	"github.com/Holatae/docctl/internal/assets"
	"github.com/Holatae/docctl/internal/keys"
	"github.com/Holatae/docctl/internal/tui"
	"github.com/Holatae/docctl/pkg/seal"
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

Ange antingen källor-mappen i ett docctl-arbetsutrymme (arkiv-mappen bredvid
förseglas), eller en godtycklig mapp med --dir.

Signeringsnyckeln är antingen en docctl-nyckelfil (--key-file) eller en
nyckel i gpg (--gpg-key). Med gpg kan befintliga nycklar, smartkort och
YubiKey användas.

Lösenfrasen för en nyckelfil frågas efter interaktivt. För automatisering kan
den i stället läsas från en fil (--pin-file) eller från miljövariabeln ` + pinEnvVar + `.

--zip och --ots går före inställningarna i .tooling/config.yaml.`,
	Example: `docctl seal MIFF/Årsakter/2025/styrelsen/2025-05-05/källor -k ~/.config/docctl/keys/MIFF_ABCD1234.asc
docctl seal --dir ./leverans --gpg-key 0123456789ABCDEF0123456789ABCDEF01234567 --zip --ots`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, _ := cmd.Flags().GetString("dir")
		if (dir == "") == (len(args) == 0) {
			return fmt.Errorf("❌ Ange antingen en källor-mapp eller --dir <mapp>")
		}

		signer, err := sealSigner(cmd)
		if err != nil {
			return err
		}

		opts := app.SealOptions{Force: forceSeal, Log: os.Stdout}
		if cmd.Flags().Changed("zip") {
			v, _ := cmd.Flags().GetBool("zip")
			opts.ZIP = &v
		}
		if cmd.Flags().Changed("ots") {
			v, _ := cmd.Flags().GetBool("ots")
			opts.OTS = &v
		}
		if dir != "" {
			return app.DoSealDir(dir, signer, opts)
		}
		return app.DoSeal(args[0], signer, opts)
	},
}

// keyStore returnerar nyckelförrådet och påminner om att flytta nycklarna
// om arbetsytan cwd har nycklar på den gamla platsen.
func keyStore(cwd string) (string, error) {
	dir, err := keys.DefaultDir()
	if err != nil {
		return "", err
	}
	if hint := app.LegacyKeysHint(app.FindProjRoot(cwd), dir); hint != "" {
		fmt.Fprintln(os.Stderr, hint)
	}
	return dir, nil
}

// sealSigner skapar signeraren utifrån --gpg-key eller --key-file.
func sealSigner(cmd *cobra.Command) (seal.Signer, error) {
	if gpgKey, _ := cmd.Flags().GetString("gpg-key"); gpgKey != "" {
		signer, err := seal.NewGPGSigner(gpgKey, "", "")
		if err != nil {
			return nil, fmt.Errorf("❌ %w", err)
		}
		return signer, nil
	}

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
		return nil, fmt.Errorf("❌ %w", err)
	}
	entity, err := keys.LoadAndUnlock(keyFile, pin)
	if err != nil {
		return nil, fmt.Errorf("❌ Kunde inte ladda nyckel: %w", err)
	}
	if weak, err := keys.HasWeakProtection(keyFile); err == nil && weak {
		fmt.Fprintf(os.Stderr, "⚠️  Nyckeln skyddas med det äldre, svagare skyddet. Kör 'docctl key protect %s' för att kryptera om den med en lösenfras.\n", seal.NewEntitySigner(entity).Fingerprint())
	}
	return seal.NewEntitySigner(entity), nil
}

var verifyCmd = &cobra.Command{
	Use:   "verify <arkiv-mapp|zip>",
	Short: "Verifierar ett förseglat arkiv",
	Long: `Verifierar ett förseglat arkiv: signaturen över ATTESTATION.md, varje fils
SHA-256, att inga filer saknas eller har lagts till, och OpenTimestamps-
stämpeln om programmet ots finns.

Att signaturen stämmer mot arkivets egen PUBLIC_KEY.asc bevisar inte vem som
har signerat. Ange därför fingeravtrycket från nyckelkontraktet med
--fingerprint, eller betrodda nycklar med --keyring.

Varje kontroll (dokumentintegritet, signatur, nyckelns giltighet,
signerarens identitet, att alla har signerat och tidsbevis) ger ett av tre
utfall: godkänd, underkänd eller kan inte fastställas. Det sista betyder att
inget fel har hittats men att underlaget inte räcker, t.ex. för att ingen
betrodd nyckel angavs.

Sökvägen kan vara arkiv-mappen, ett ZIP-arkivpaket, källor-mappen eller
mötesmappen. Exit-koden är 1 om arkivet är ändrat, en signatur eller nyckel
är ogiltig eller någon inte har signerat, annars 0. Med --strict är den 1
även när resultatet inte kan fastställas, så att bara ett helt godkänt
resultat ger 0.`,
	Example: `docctl verify MIFF/Årsakter/2025/styrelsen/2025-05-05/arkiv --fingerprint "B45B 6781 8018 218A C5A6  89EA A15B E32D EB2C 51A0"
docctl verify 2025-05-05_Arkivpaket.zip --keyring foreningens-nycklar.asc`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		fps, _ := cmd.Flags().GetStringArray("fingerprint")
		keyring, _ := cmd.Flags().GetString("keyring")
		noOTS, _ := cmd.Flags().GetBool("no-ots")
		strict, _ := cmd.Flags().GetBool("strict")
		noZIPLimits, _ := cmd.Flags().GetBool("no-zip-limits")
		return app.DoVerify(args[0], app.VerifyOptions{
			Fingerprints: fps,
			KeyringPath:  keyring,
			OTS:          !noOTS,
			Strict:       strict,
			NoZIPLimits:  noZIPLimits,
		}, os.Stdout)
	},
}

var keyCmd = &cobra.Command{
	Use:   "key",
	Short: "Hanterar nycklar för signering",
	Long: `Hanterar den lokala nyckelkatalogen.

För att flera personer ska kunna signera samma dokument behöver den som
förbereder signeringen de andras publika nycklar. Varje person exporterar sin
publika nyckel med 'docctl key export' och skickar den. Mottagaren importerar
den med 'docctl key import'. Nycklarna sparas i nyckelförrådet utanför
arbetsytan ('docctl key dir' visar var).`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return cmd.Help()
	},
}

var keyImportCmd = &cobra.Command{
	Use:     "import <nyckelfil>",
	Short:   "Importerar en annan persons publika nyckel",
	Example: `docctl key import bertil.asc --org MIFF`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		org, _ := cmd.Flags().GetString("org")
		store, err := keyStore(cwd)
		if err != nil {
			return err
		}
		meta, err := app.ImportSignerKey(cwd, store, org, args[0])
		if err != nil {
			return err
		}
		fmt.Printf("✅ Importerade nyckeln för %s <%s>\n", meta.Name, meta.Email)
		fmt.Printf("   Fingeravtryck: %s\n", keys.FormatFingerprint(meta.Fingerprint))
		fmt.Println("   Jämför fingeravtrycket med personens nyckelkontrakt innan nyckeln används.")
		return nil
	},
}

var keyListCmd = &cobra.Command{
	Use:   "list",
	Short: "Listar egna och importerade nycklar",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		org, _ := cmd.Flags().GetString("org")
		store, err := keyStore(cwd)
		if err != nil {
			return err
		}
		return app.ListSignerKeys(cwd, store, org, os.Stdout)
	},
}

var keyExportCmd = &cobra.Command{
	Use:     "export <fingeravtryck>",
	Short:   "Exporterar den publika delen av en egen nyckel",
	Example: `docctl key export "B45B 6781 8018 218A C5A6 89EA A15B E32D EB2C 51A0" -o anna.asc`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		output, _ := cmd.Flags().GetString("output")
		store, err := keyStore(cwd)
		if err != nil {
			return err
		}
		if output == "" {
			return app.ExportOwnPublicKey(store, args[0], os.Stdout)
		}
		var buf bytes.Buffer
		if err := app.ExportOwnPublicKey(store, args[0], &buf); err != nil {
			return err
		}
		if err := os.WriteFile(output, buf.Bytes(), 0o644); err != nil {
			return fmt.Errorf("kunde inte skriva %s: %w", output, err)
		}
		fmt.Println("✅ Publik nyckel sparad i", output)
		return nil
	},
}

var keyProtectCmd = &cobra.Command{
	Use:   "protect <fingeravtryck>",
	Short: "Krypterar om en egen nyckel med en ny lösenfras och starkare skydd",
	Long: `Krypterar om en egen privat nyckel med Argon2 och AEAD (RFC 9580) och en ny
lösenfras på minst ` + fmt.Sprint(keys.MinPassphraseLength) + ` tecken.

Nycklar som skapats med äldre versioner av docctl skyddas av en PIN-kod och
ett svagare skydd. Om nyckelfilen läcker kan en kort PIN-kod gissas på kort
tid. Nyckeln och dess fingeravtryck ändras inte, så befintliga signaturer
och nyckelkontrakt gäller fortfarande.

Obs: GnuPG före version 2.5 kan inte läsa nycklar med det nya skyddet.`,
	Example: `docctl key protect "B45B 6781 8018 218A C5A6 89EA A15B E32D EB2C 51A0"`,
	Args:    cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		store, err := keyStore(cwd)
		if err != nil {
			return err
		}
		path, err := app.OwnKeyFile(store, args[0])
		if err != nil {
			return err
		}
		ask := terminalPromptLabel("Nuvarande lösenfras eller PIN-kod")
		if ask == nil {
			return fmt.Errorf("❌ 'key protect' måste köras i en terminal")
		}
		old, err := ask()
		if err != nil {
			return err
		}
		newPass, err := terminalPromptLabel("Ny lösenfras")()
		if err != nil {
			return err
		}
		if err := keys.ValidatePassphrase(string(newPass)); err != nil {
			return fmt.Errorf("❌ %w", err)
		}
		again, err := terminalPromptLabel("Upprepa den nya lösenfrasen")()
		if err != nil {
			return err
		}
		if !bytes.Equal(newPass, again) {
			return fmt.Errorf("❌ lösenfraserna matchar inte")
		}
		if err := keys.Reprotect(path, old, newPass); err != nil {
			return fmt.Errorf("❌ %w", err)
		}
		fmt.Println("✅ Nyckeln är omkrypterad med det nya skyddet.")
		return nil
	},
}

var keyMigrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Flyttar nycklarna från arbetsytans .keys/ till nyckelförrådet",
	Long: `Flyttar egna nycklar, återkallningscertifikat, nyckelkontrakt och
importerade publika nycklar från arbetsytans .keys/ till nyckelförrådet
utanför arbetsytan (` + "`docctl key dir`" + ` visar var det ligger).

Nycklar i arbetsytan följer med när arbetsytan synkas med en molntjänst
eller kopieras. Filer som redan finns med annat innehåll i nyckelförrådet
skrivs aldrig över utan ligger kvar.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		cwd, err := os.Getwd()
		if err != nil {
			return err
		}
		root := app.FindProjRoot(cwd)
		if root == "" {
			return fmt.Errorf("❌ hittar inget docctl-arbetsutrymme här (.tooling saknas)")
		}
		store, err := keys.DefaultDir()
		if err != nil {
			return err
		}
		return app.MigrateKeys(root, store, os.Stdout)
	},
}

var keyDirCmd = &cobra.Command{
	Use:   "dir",
	Short: "Visar var nyckelförrådet ligger",
	Long:  "Visar var nyckelförrådet ligger. Platsen kan ändras med miljövariabeln " + keys.EnvKeysDir + ".",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		store, err := keys.DefaultDir()
		if err != nil {
			return err
		}
		fmt.Println(store)
		return nil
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
	sealCmd.Flags().String("pin-file", "", "Fil som innehåller lösenfrasen (för automatisering, bör ha rättigheterna 600)")
	sealCmd.Flags().StringP("pin", "p", "", "Föråldrad och osäker: lösenfrasen syns i skalhistoriken och processlistan")
	sealCmd.Flags().String("gpg-key", "", "Signera med en nyckel i gpg (fingeravtryck), i stället för --key-file")
	sealCmd.Flags().String("dir", "", "Försegla en godtycklig mapp i stället för arkivet bredvid en källor-mapp")
	sealCmd.Flags().Bool("zip", false, "Skapa ett ZIP-arkivpaket (går före config.yaml)")
	sealCmd.Flags().Bool("ots", false, "Tidsstämpla med OpenTimestamps (går före config.yaml)")
	sealCmd.MarkFlagsOneRequired("key-file", "gpg-key")
	sealCmd.MarkFlagsMutuallyExclusive("key-file", "gpg-key")
	sealCmd.MarkFlagsMutuallyExclusive("gpg-key", "pin")
	sealCmd.MarkFlagsMutuallyExclusive("gpg-key", "pin-file")
	buildCmd.Flags().BoolVarP(&forceBuild, "force", "f", false, "Tvinga ombyggnad")
	sealCmd.Flags().BoolVarP(&forceSeal, "force", "f", false, "Tvinga omförsegling")

	// Init behövs inte längre via argument nu när TUI ritar upp miljön så bra,
	// men vi behåller rootCmd för gränssnittet.
	orgCmd.AddCommand(orgAddCmd)
	verifyCmd.Flags().StringArray("fingerprint", nil, "Betrott fullständigt fingeravtryck (kan anges flera gånger)")
	verifyCmd.Flags().String("keyring", "", "Fil med betrodda publika nycklar att verifiera mot i stället för arkivets PUBLIC_KEY.asc")
	verifyCmd.Flags().Bool("no-ots", false, "Hoppa över kontrollen av OpenTimestamps-stämpeln")
	verifyCmd.Flags().Bool("no-zip-limits", false, "Stäng av säkerhetsgränserna för ZIP-arkiv (antal filer, storlek, komprimeringsgrad). Bara för arkiv från en källa du litar på")
	verifyCmd.Flags().Bool("strict", false, "Ge exit-kod 1 om resultatet inte kan fastställas, t.ex. utan betrodd nyckel")

	keyImportCmd.Flags().String("org", "", "Föreningen (kortnamn) som nyckeln hör till")
	_ = keyImportCmd.MarkFlagRequired("org")
	keyListCmd.Flags().String("org", "", "Visa bara nycklar för en förening")
	keyExportCmd.Flags().StringP("output", "o", "", "Fil att spara nyckeln i (standard: skriv till skärmen)")
	keyCmd.AddCommand(keyImportCmd, keyListCmd, keyExportCmd, keyProtectCmd, keyMigrateCmd, keyDirCmd)

	rootCmd.Version = app.Version()
	rootCmd.AddCommand(buildCmd, sealCmd, verifyCmd, keyCmd, initCmd, orgCmd, updateTemplatesCmd)
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Fel:", err)
		os.Exit(1)
	}
}
