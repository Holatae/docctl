package tui

import (
	"fmt"
	"github.com/Holatae/docctl/internal/app"
	"github.com/Holatae/docctl/internal/keys"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/huh"
)

func createMainMenuForm() *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("action").Title("Huvudmeny").Options(
				huh.NewOption("✨ Skapa dokument / möte (Init)", "init"),
				huh.NewOption("🏗️ Bygg dokument (Build)", "build"),
				huh.NewOption("🔒 Försegla arkiv (Seal)", "seal"),
				huh.NewOption("⚙️ Inställningar", "settings"),
				huh.NewOption("❌ Avsluta", "exit"),
			),
		),
	)
}

func createSettingsMenuForm() *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("action").Title("Inställningar").Options(
				huh.NewOption("➕ Lägg till ny förening", "ny_org"),
				huh.NewOption("✏️ Redigera befintlig förening", "redigera_org"),
				huh.NewOption("📦 Hantera ZIP-arkivering (AIP)", "toggle_zip"),
				huh.NewOption("🕑 Hantera Opentimestamps", "toggle_ots"),
				huh.NewOption("🔄 Uppdatera standardmallar", "update_templates"),
				huh.NewOption("🔑 Nyckelhantering", "key_management"),
				huh.NewOption("⬅️ Tillbaka till Huvudmenyn", "back"),
			),
		),
	)
}

func createKeyManagementMenuForm() *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("action").Title("Nyckelhantering").Options(
				huh.NewOption("✨ Skapa ny signeringsnyckel", "generate"),
				huh.NewOption("📋 Visa befintliga nycklar", "list"),
				huh.NewOption("📤 Exportera publik nyckel", "export_key"),
				huh.NewOption("📜 Skapa nyckelkontrakt", "key_contract"),
				huh.NewOption("⬅️ Tillbaka till Inställningar", "back"),
			),
		),
	)
}

func createKeySelectionForActionForm(allKeys []keys.KeyMeta, title string) *huh.Form {
	var options []huh.Option[string]
	for _, k := range allKeys {
		label := fmt.Sprintf("[%s] %s (%s) FP:%s", k.OrgID, k.Name, k.Label, keys.FormatFingerprint(k.Fingerprint))
		options = append(options, huh.NewOption(label, k.Fingerprint))
	}
	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("key").Title(title).Options(options...),
		),
	)
}

func createKeyContractForm(allKeys []keys.KeyMeta) *huh.Form {
	var options []huh.Option[string]
	for _, k := range allKeys {
		label := fmt.Sprintf("[%s] %s (%s) FP:%s", k.OrgID, k.Name, k.Label, keys.FormatFingerprint(k.Fingerprint))
		options = append(options, huh.NewOption(label, k.Fingerprint))
	}
	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("key").Title("Välj nyckel för deklaration").Options(options...),
			huh.NewInput().Key("key_dir").Title("Publik nyckelkatalog (URL)").
				Placeholder("https://keys.example.com/").
				Description("Lämna tom om du inte har en katalog — visas som platshållare i dokumentet."),
		),
	)
}

func createKeyActionResultForm(msg string) *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewNote().Title("✅ Klart").Description(msg),
			huh.NewConfirm().Key("ok").Affirmative("OK").Negative(""),
		),
	)
}

func createErrorResultForm(title string, msg string) *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewNote().Title("❌ "+title).Description(msg),
			huh.NewConfirm().Key("ok").Affirmative("OK").Negative(""),
		),
	)
}

func createKeyListForm(allKeys []keys.KeyMeta) *huh.Form {
	var options []huh.Option[string]
	for _, k := range allKeys {
		label := fmt.Sprintf("[%s] %s (%s) – %s  FP:%s  Skapad:%s",
			k.OrgID, k.Name, k.Label, k.Email, keys.FormatFingerprint(k.Fingerprint),
			k.Created.Format("2006-01-02"))
		options = append(options, huh.NewOption(label, k.Fingerprint))
	}
	options = append(options, huh.NewOption("⬅️ Tillbaka", "back"))
	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("key").Title("Befintliga nycklar").Options(options...),
		),
	)
}

func createKeySelectionForm(orgKeys []keys.KeyMeta) *huh.Form {
	var options []huh.Option[string]
	for _, k := range orgKeys {
		label := fmt.Sprintf("%s (%s) – %s [%s]", k.Name, k.Label, k.Email, keys.FormatFingerprint(k.Fingerprint))
		options = append(options, huh.NewOption(label, k.Fingerprint))
	}
	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("key").Title("Välj signeringsnyckel").Options(options...),
		),
	)
}

func createPinInputForm() *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewInput().Title("Lösenfras:").Key("pin").EchoMode(huh.EchoModePassword),
		),
	)
}

func createGenerateKeyForm(orgs map[string]app.Association) *huh.Form {
	// pin delas mellan fälten så att bekräftelsen kan jämföras direkt.
	var pin string
	var orgOptions []huh.Option[string]
	for _, org := range orgs {
		if org.Name == "" {
			continue
		}
		orgOptions = append(orgOptions, huh.NewOption(fmt.Sprintf("(%s) %s", org.Id, org.Name), org.Id))
	}

	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("org").Title("Förening").Options(orgOptions...),
			huh.NewInput().Title("Ditt namn:").Key("name").Placeholder("Victor Andersson").
				Description("Följer med varje arkiv du signerar, så att mottagaren ser vem som har signerat.").
				Validate(notEmpty("Namnet")),
			huh.NewInput().Title("Etikett (t.ex. Primär 2025):").Key("label").Placeholder("Primär 2025"),
			huh.NewInput().Title("E-post (valfritt):").Key("email").
				Description("Lämna helst tomt. Allt i nyckelns identitet följer med varje arkiv du signerar och kan aldrig tas bort därifrån."),
			huh.NewSelect[string]().Key("expiry").Title("Giltighetstid").Options(
				huh.NewOption("1 år (rekommenderas)", "1y"),
				huh.NewOption("2 år", "2y"),
				huh.NewOption("3 år", "3y"),
				huh.NewOption("Inget utgångsdatum", "none"),
			),
			huh.NewInput().Title("Lösenfras:").Key("pin").EchoMode(huh.EchoModePassword).
				Description(fmt.Sprintf("Minst %d tecken, gärna några slumpvis valda ord. Skyddar nyckeln om nyckelfilen skulle läcka.", keys.MinPassphraseLength)).
				Value(&pin).Validate(keys.ValidatePassphrase),
			huh.NewInput().Title("Bekräfta lösenfrasen:").Key("pin_confirm").EchoMode(huh.EchoModePassword).
				Validate(func(s string) error {
					if s != pin {
						return fmt.Errorf("lösenfraserna matchar inte")
					}
					return nil
				}),
		),
	)
}

func askForNewOrgDetailsForm() *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewInput().Title("Kortnamn/ID (t.ex. SVDK):").Key("org_id").Validate(app.ValidateOrgID),
			huh.NewInput().Title("Fullt namn:").Key("org_name").Validate(notEmpty("Namnet")),
			huh.NewInput().Title("Org.Nr:").Key("org_number"),
		),
	)
}

func editOrgDetailsForm(name *string, number *string) *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewInput().Title("Fullt namn:").Key("org_name").Value(name),
			huh.NewInput().Title("Org.Nr:").Key("org_number").Value(number),
		),
	)
}

func createChooseOrgForm(orgs map[string]app.Association, title string, allowCreateNew bool) *huh.Form {
	var options []huh.Option[string]

	// 1. Visa alla föreningar
	for _, org := range orgs {
		if org.Name == "" {
			continue
		}
		showText := fmt.Sprintf("(%s) %s", org.Id, org.Name)
		options = append(options, huh.NewOption(showText, org.Id))
	}
	// 2. Ska skapa ny förening visas
	if allowCreateNew {
		options = append(options, huh.NewOption("Skapa ny förening ....", "create_new"))
	}

	// 3. Tillbaka knappen
	options = append(options, huh.NewOption("Tillbaka", "back"))

	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("selected_org").Title(title).Options(options...)))
}

func askConfirmTemplateUpdateForm() *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Key("confirm").
				Title("🔄 Uppdatera standardmallar?").
				Description("Detta kommer att skriva över ALLA standardmallar i .tooling/mallar/ med de inbyggda originalmallarna. Eventuella egna ändringar i dessa filer kommer att gå förlorade.").
				Affirmative("Ja, skriv över mallarna!").
				Negative("Nej, avbryt"))).WithTheme(huh.ThemeBase16())
}

func createConfirmForm(key string, title string, description string, currentVal bool) *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Key(key).
				Title(title).
				Description(description).
				Value(&currentVal),
		),
	).WithTheme(huh.ThemeBase16())
}

func chooseBodyForm(org app.Association) *huh.Form {
	var options []huh.Option[string]

	for _, o := range org.Body {
		options = append(options, huh.NewOption(o, o))
	}
	options = append(options, huh.NewOption("Skapa nytt organ ....", "create_new"))

	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("selected_body").Title("Vilket organ?").Options(options...),
		),
	)
}

func chooseSubcategoryForm(cwd string, org app.Association, pathParts []string, title string, excludeDirs ...string) *huh.Form {
	elements := append([]string{cwd, org.Id}, pathParts...)
	subcategoryPath := filepath.Join(elements...)

	var categoryOptions []huh.Option[string]
	entries, err := os.ReadDir(subcategoryPath)
	if err == nil {
		for _, e := range entries {
			if e.IsDir() {
				excluded := false
				for _, excl := range excludeDirs {
					if e.Name() == excl {
						excluded = true
						break
					}
				}
				if excluded {
					continue
				}
				categoryOptions = append(categoryOptions, huh.NewOption(e.Name(), e.Name()))
			}
		}
	}
	categoryOptions = append(categoryOptions, huh.NewOption("➕ Skapa ny kategori...", "create_new"))

	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("selected_document_type").Title(title).Options(categoryOptions...),
		),
	)
}

func chooseDocumentTypeForm() *huh.Form {
	var options []huh.Option[string]
	options = append(options, huh.NewOption("📝 Protokoll (Årsakter)", string(DocumentTypeProtokoll)))
	options = append(options, huh.NewOption("📜 Styrdokument/Policy (Grundakter)", string(DocumentTypeStyrdokument)))
	options = append(options, huh.NewOption("🤝 Andra dokument (Grundakter)", string(DocumentTypeOther)))

	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("document_type").Title("Vad vill du skapa?").Options(options...),
		),
	)
}

func createFirstRunForm() *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Key("action").
				Title("Tom mapp upptäckt!").
				Description("Det verkar inte finnas något arkiv här.\nVill du initiera ett nytt Föreningsarkiv i denna mapp?").
				Affirmative("Ja, bygg arkivet!").
				Negative("Nej, avbryt"),
		),
	)
}

func genericInputForm(title string, key string, validate func(string) error) *huh.Form {
	input := huh.NewInput().Title(title).Key(key)
	if validate != nil {
		input = input.Validate(validate)
	}
	return huh.NewForm(huh.NewGroup(input))
}

// validName returnerar en validator för namn som används som mappnamn.
func validName(what string) func(string) error {
	return func(s string) error { return app.ValidateName(s, what) }
}

func notEmpty(what string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s får inte vara tomt", what)
		}
		return nil
	}
}

func listAllDocumentsFromAssociation(cwd string, org app.Association) *huh.Form {
	searchPath := filepath.Join(cwd, org.Id)
	var docsOptions []huh.Option[string]

	_ = filepath.WalkDir(searchPath, func(path string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() && d.Name() == "källor" {
			relPath, _ := filepath.Rel(searchPath, filepath.Dir(path))
			docsOptions = append(docsOptions, huh.NewOption(relPath, relPath))
		}
		return nil
	})

	if len(docsOptions) == 0 {
		docsOptions = append(docsOptions, huh.NewOption("Gå tillbaka", "back"))
		return huh.NewForm(
			huh.NewGroup(
				huh.NewSelect[string]().Title("Inga dokument hittades").Options(docsOptions...).Key("document"),
			),
		)
	}
	docsOptions = append(docsOptions, huh.NewOption("Gå tillbaka", "back"))

	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Title("Vilket dokument?").Options(docsOptions...).Key("document"),
		),
	)
}

func listAllBuildDocumentsFromAssociation(cwd string, org app.Association) *huh.Form {
	searchPath := filepath.Join(cwd, org.Id)
	var docsOptions []huh.Option[string]

	_ = filepath.WalkDir(searchPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if d.IsDir() && d.Name() == "arkiv" {
			pdfFiles, globErr := filepath.Glob(filepath.Join(path, "*.pdf"))
			if globErr == nil && len(pdfFiles) > 0 {
				relPath, _ := filepath.Rel(searchPath, filepath.Dir(path))
				docsOptions = append(docsOptions, huh.NewOption(relPath, relPath))
			}
			return filepath.SkipDir
		}

		return nil
	})

	if len(docsOptions) == 0 {
		docsOptions = append(docsOptions, huh.NewOption("Gå tillbaka", "back"))
		return huh.NewForm(
			huh.NewGroup(
				huh.NewSelect[string]().Title("Inga dokument hittades").Options(docsOptions...).Key("document"),
			),
		)
	}
	docsOptions = append(docsOptions, huh.NewOption("Gå tillbaka", "back"))

	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Title("Vilket dokument?").Options(docsOptions...).Key("document"),
		),
	)
}

func chooseSourceFormatForm() *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("source_format").Title("Välj källformat").Options(
				huh.NewOption("📝 Markdown (standard)", string(SourceFormatMarkdown)),
				huh.NewOption("📄 OpenDocument Text / FODT", string(SourceFormatFODT)),
			),
		),
	)
}

func chooseFODTTemplateForm(templates []string) *huh.Form {
	options := []huh.Option[string]{
		huh.NewOption("Tom (standard)", "__blank__"),
	}
	for _, p := range templates {
		name := filepath.Base(p)
		options = append(options, huh.NewOption(name, p))
	}
	return huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().Key("fodt_template").Title("Välj FODT-mall").Options(options...),
		),
	)
}

func askGenericYesOrNowForm(title string, description string, key string) *huh.Form {
	return huh.NewForm(
		huh.NewGroup(
			huh.NewConfirm().
				Key(key).
				Title(title).
				Description(description),
		),
	).WithTheme(huh.ThemeBase16())
}
