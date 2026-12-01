package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"docctl/internal/assets"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

// RunCmd runs a given command in the terminal
func RunCmd(name string, args ...string) error {
	return RunCmdIn("", name, args...)
}

// RunCmdIn kör ett kommando i katalogen dir ("" = aktuell katalog).
func RunCmdIn(dir string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir

	// Fånga stderr (felmeddelanden) i en buffer istället för en komplicerad pipe
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	// cmd.Run() utför kommandot och väntar tills det är klart
	err := cmd.Run()
	if err != nil {
		// Baka in stderr i det returnerade felet så att det syns tydligt i terminalen
		return fmt.Errorf("fel vid körning av %s: %w\nOutput: %s", name, err, stderr.String())
	}

	return nil
}

// ============================================
// HJÄLPFUNKTIONER
// ============================================

func HashFile(filePath string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = f.Close()
	}()

	h := sha256.New()

	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// isSystemFile rapporterar om ett filnamn är ett operativsystemsartefakt
// som aldrig ska ingå i manifest, ZIP eller kopieras till arkivet.
func isSystemFile(name string) bool {
	switch name {
	case ".DS_Store", "Thumbs.db", "desktop.ini":
		return true
	}
	return strings.HasPrefix(name, "._")
}

func copyDir(src string, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if isSystemFile(info.Name()) {
			return nil
		}
		relPath, err := filepath.Rel(src, path)
		if err != nil {
			return fmt.Errorf("kunde inte beräkna relativ sökväg för %s: %w", path, err)
		}
		dstPath := filepath.Join(dst, relPath)
		if info.IsDir() {
			return os.MkdirAll(dstPath, info.Mode().Perm()|0o700)
		}
		return copyRegularFile(path, dstPath)
	})
}

// copyRegularFile kopierar src till dst och stänger båda filerna innan den
// returnerar, så att fel vid skrivning inte sväljs.
func copyRegularFile(src, dst string) (err error) {
	srcFile, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("kunde inte öppna %s: %w", src, err)
	}
	defer func() { _ = srcFile.Close() }()

	dstFile, err := os.Create(dst)
	if err != nil {
		return fmt.Errorf("kunde inte skapa %s: %w", dst, err)
	}
	defer func() {
		if cerr := dstFile.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("kunde inte skriva %s: %w", dst, cerr)
		}
	}()

	if _, err := io.Copy(dstFile, srcFile); err != nil {
		return fmt.Errorf("kunde inte kopiera %s till %s: %w", src, dst, err)
	}
	return nil
}

// createOrgTemplateFiles hanterar endast filsystemet för en ny organisation.
// Liten begynnelsebokstav gör att den inte syns utåt (t.ex. för TUI:t).
func createOrgTemplateFiles(projRoot, orgID, orgName, orgNumber string) error {
	mallDir := filepath.Join(projRoot, orgID, "mallar")
	if err := os.MkdirAll(mallDir, 0o755); err != nil {
		return fmt.Errorf("kunde inte skapa mallmappen: %w", err)
	}

	outPath := filepath.Join(mallDir, orgID+".typ")

	// Skapa bara filen om den inte redan finns (så vi inte skriver över egna anpassningar)
	if _, err := os.Stat(outPath); err == nil {
		// Filen finns redan, vi är klara.
		return nil
	} else if !os.IsNotExist(err) {
		// Ett oväntat läsfel inträffade
		return fmt.Errorf("kunde inte kontrollera status på filen %s: %w", outPath, err)
	}

	// Läs in mallen från assets (vi behöver inte skicka in embed.FS som parameter längre)
	templateData, err := assets.Files.ReadFile("embeds/org_mall_template.typ")
	if err != nil {
		return fmt.Errorf("kunde inte läsa inbyggd mall 'org_mall_template.typ': %w", err)
	}

	// Hitta och ersätt våra platshållare!
	content := string(templateData)
	// Värdena hamnar i Typst-strängar ("…") och måste escapas så att t.ex.
	// citattecken eller backslash i namnet inte bryter strängen.
	content = strings.ReplaceAll(content, "{{ORG_NAMN}}", typstStringContent(orgName))
	content = strings.ReplaceAll(content, "{{ORG_NUMMER}}", typstStringContent(orgNumber))

	// Spara den nya filen
	if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
		return fmt.Errorf("kunde inte skriva mallfilen %s: %w", outPath, err)
	}

	return nil
}

// typstStringContent escapar s så att det kan stå mellan citattecken i en
// Typst-sträng. Inuti en sträng tolkas inget som markup eller kod, så det
// räcker att escapa backslash, citattecken och styrtecken.
func typstStringContent(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u{%x}`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// CreateOrganization är huvudfunktionen för att skapa en ny förening.
// Den skapar konfigurationen och genererar standardmallar.
func CreateOrganization(projRoot, orgID, orgName, orgNumber string) error {
	if err := ValidateOrgID(orgID); err != nil {
		return err
	}
	if err := validateText(orgName, "föreningens namn"); err != nil {
		return err
	}
	for _, r := range orgNumber {
		if unicode.IsControl(r) {
			return fmt.Errorf("organisationsnumret får inte innehålla radbrytningar eller andra styrtecken")
		}
	}

	// 1. Ladda befintlig konfiguration
	cfg, err := LoadConfig(projRoot)
	if err != nil {
		return fmt.Errorf("kunde inte ladda konfiguration: %w", err)
	}

	// 2. Säkerställ att mappen (Foreningar) är initialiserad så vi slipper nil-pointer krascher
	if cfg.Foreningar == nil {
		cfg.Foreningar = make(map[string]Association)
	}

	// 3. Kolla om organisationen redan existerar
	if _, exists := cfg.Foreningar[orgID]; exists {
		return fmt.Errorf("organisationen '%s' existerar redan", orgID)
	}

	// 4. Skapa organisationen i konfigurationen med standardorgan
	cfg.Foreningar[orgID] = Association{
		Name:      orgName,
		OrgNummer: orgNumber,
		Body:      []string{"styrelsen", "årsmöte"}, // Lägg till dina standardorgan här
	}

	// 5. Spara konfigurationen först. Går detta fel, backar vi ur direkt.
	if err := SaveConfig(projRoot, cfg); err != nil {
		return fmt.Errorf("kunde inte spara konfigurationen för %s: %w", orgID, err)
	}

	// 6. Skapa mallfiler på disken
	if err := createOrgTemplateFiles(projRoot, orgID, orgName, orgNumber); err != nil {
		return fmt.Errorf("kunde inte skapa mallfiler för %s: %w", orgID, err)
	}

	return nil
}

func CreateZipArchive(srcDir string, destZip string) (err error) {
	zipFile, err := os.Create(destZip)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := zipFile.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("kunde inte skriva ZIP-filen: %w", cerr)
		}
	}()

	archive := zip.NewWriter(zipFile)

	walkErr := filepath.Walk(srcDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || isSystemFile(info.Name()) {
			return nil
		}

		relPath, err := filepath.Rel(srcDir, path)
		if err != nil {
			return fmt.Errorf("kunde inte beräkna relativ sökväg för %s: %w", path, err)
		}
		header, err := zip.FileInfoHeader(info)
		if err != nil {
			return fmt.Errorf("kunde inte skapa ZIP-header för %s: %w", relPath, err)
		}
		// ZIP-specifikationen kräver '/' som separator oavsett OS.
		header.Name = filepath.ToSlash(relPath)
		header.Method = zip.Deflate

		writer, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		return copyIntoWriter(writer, path)
	})
	if walkErr != nil {
		_ = archive.Close()
		return walkErr
	}

	// Close skriver ZIP-filens central directory, så felet måste kontrolleras.
	if err := archive.Close(); err != nil {
		return fmt.Errorf("kunde inte slutföra ZIP-arkivet: %w", err)
	}
	return nil
}

func copyIntoWriter(w io.Writer, path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	_, err = io.Copy(w, file)
	return err
}

// defaultGitignoreLines skrivs till .gitignore vid init. Rader som redan finns
// i en befintlig .gitignore läggs inte till igen.
var defaultGitignoreLines = []string{
	"# Dolda macOS/Windows-filer",
	".DS_Store",
	"Thumbs.db",
	"",
	"# Temporära filer från byggmotorn",
	"*_temp.typ",
	"",
	"# Privata signeringsnycklar – ska ALDRIG versionshanteras",
	".keys/",
}

// defaultGitattributesLines ser till att git aldrig ändrar radslut i
// förseglade arkiv, eftersom det skulle ogiltigförklara hashar och signatur.
var defaultGitattributesLines = []string{
	"# Förseglade arkiv får aldrig radslutskonverteras, annars bryts signaturen",
	"**/arkiv/** -text",
}

// appendMissingLines lägger till de rader i lines som saknas i filen path.
// Kommentarer och tomma rader läggs bara till om filen skapas från början.
func appendMissingLines(path string, lines []string) error {
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("kunde inte läsa %s: %w", path, err)
	}
	if errors.Is(err, os.ErrNotExist) {
		return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}

	present := map[string]bool{}
	for _, l := range strings.Split(string(existing), "\n") {
		present[strings.TrimSpace(l)] = true
	}
	var missing []string
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") || present[t] {
			continue
		}
		missing = append(missing, l)
	}
	if len(missing) == 0 {
		return nil
	}

	var b strings.Builder
	b.Write(existing)
	if len(existing) > 0 && !bytes.HasSuffix(existing, []byte("\n")) {
		b.WriteString("\n")
	}
	b.WriteString("\n# Tillagt av docctl\n")
	b.WriteString(strings.Join(missing, "\n") + "\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// FirstTimeRun creates all relevant folders and files
func FirstTimeRun(toolingDir string, cwd string, embeddedFiles embed.FS) (err error) {
	// 1. Skapa mappar
	mallarDir := filepath.Join(toolingDir, "mallar")
	if err := os.MkdirAll(mallarDir, 0o755); err != nil {
		return fmt.Errorf("could not create mallar directory: %w", err)
	}

	// 2. Automagisk uppackning: Läs alla filer som bäddades in i "embeds"-mappen!
	files, err := embeddedFiles.ReadDir("embeds")
	if err != nil {
		return fmt.Errorf("couldn't read embeds dir: %w", err)
	}

	for _, file := range files {
		if !file.IsDir() && strings.HasSuffix(file.Name(), ".typ") {
			contains, err := embeddedFiles.ReadFile("embeds/" + file.Name())
			if err != nil {
				return fmt.Errorf("could not read embedded file %s: %w", file.Name(), err)
			}
			path := filepath.Join(mallarDir, file.Name())
			if err := os.WriteFile(path, contains, 0o644); err != nil {
				return fmt.Errorf("cannot write file: %w", err)
			}
		}
	}

	// Skapa tom katalog för användarens FODT-mallar
	fodtMallarDir := filepath.Join(mallarDir, "fodt")
	if err := os.MkdirAll(fodtMallarDir, 0o755); err != nil {
		return fmt.Errorf("could not create fodt mallar directory: %w", err)
	}

	// Skapa standardkonfigurationen om den saknas (LoadConfig skriver inte).
	configPath := filepath.Join(toolingDir, "config.yaml")
	if _, err := os.Stat(configPath); errors.Is(err, os.ErrNotExist) {
		if err := SaveConfig(filepath.Dir(toolingDir), DefaultConfig()); err != nil {
			return err
		}
	}

	// 3. .gitignore och .gitattributes: lägg bara till det som saknas, så att
	// användarens egna rader aldrig skrivs över.
	if err := appendMissingLines(filepath.Join(cwd, ".gitignore"), defaultGitignoreLines); err != nil {
		return fmt.Errorf("could not write .gitignore: %w", err)
	}
	if err := appendMissingLines(filepath.Join(cwd, ".gitattributes"), defaultGitattributesLines); err != nil {
		return fmt.Errorf("could not write .gitattributes: %w", err)
	}

	// 4. Initiera Git automatiskt (om git finns och mappen inte redan är ett repo)
	if _, err := os.Stat(filepath.Join(cwd, ".git")); errors.Is(err, os.ErrNotExist) {
		if _, err := exec.LookPath("git"); err == nil {
			fmt.Println("   -> Sätter upp versionshantering (git init)...")
			if err := RunCmdIn(cwd, "git", "init"); err != nil {
				return fmt.Errorf("git init failed: %w", err)
			}
		}
	}

	fmt.Println("✅ Arbetsutrymme skapat! Du är redo att köra.")
	return nil
}

// UpdateTemplates overwrites all embedded standard templates in the active workspace's .tooling/mallar/ directory
func UpdateTemplates(cwd string, embeddedFiles embed.FS) error {
	toolingDir := filepath.Join(cwd, ".tooling")
	mallarDir := filepath.Join(toolingDir, "mallar")

	if err := os.MkdirAll(mallarDir, 0o755); err != nil {
		return fmt.Errorf("could not create mallar directory: %w", err)
	}

	files, err := embeddedFiles.ReadDir("embeds")
	if err != nil {
		return fmt.Errorf("could not read embedded templates: %w", err)
	}

	for _, file := range files {
		if !file.IsDir() && strings.HasSuffix(file.Name(), ".typ") {
			contains, err := embeddedFiles.ReadFile("embeds/" + file.Name())
			if err != nil {
				return fmt.Errorf("could not read embedded file %s: %w", file.Name(), err)
			}
			path := filepath.Join(mallarDir, file.Name())
			if err := os.WriteFile(path, contains, 0o644); err != nil {
				return fmt.Errorf("could not write file %s: %w", file.Name(), err)
			}
		}
	}

	return nil
}

// ErrDocumentExists returneras när ett dokument som ska skapas redan finns.
var ErrDocumentExists = errors.New("dokumentet finns redan")

// writeNewFile skapar path med innehållet data, men bara om filen inte redan
// finns. Befintliga dokument skrivs aldrig över.
func writeNewFile(path string, data []byte) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %s", ErrDocumentExists, path)
	}
	if err != nil {
		return fmt.Errorf("kunde inte skapa %s: %w", path, err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("kunde inte skriva %s: %w", path, cerr)
		}
	}()
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("kunde inte skriva %s: %w", path, err)
	}
	return nil
}

func CreateProtokoll(cwd string, orgId string, body string, date string) error {
	if err := ValidateName(orgId, "föreningens kortnamn"); err != nil {
		return err
	}
	if err := ValidateName(body, "organets namn"); err != nil {
		return err
	}
	if err := ValidateDate(date); err != nil {
		return err
	}

	cfg, err := LoadConfig(cwd)
	if err != nil {
		return fmt.Errorf("kunde inte ladda konfiguration: %w", err)
	}

	currentOrg, ok := cfg.Foreningar[orgId]
	if !ok {
		return fmt.Errorf("föreningen '%s' finns inte i konfigurationen", orgId)
	}

	year := date[:4]
	basePath := filepath.Join(cwd, orgId, "Årsakter", year, body, date, "källor")
	mdPath := filepath.Join(basePath, "protokoll.md")
	if _, err := os.Stat(mdPath); err == nil {
		return fmt.Errorf("%w: %s", ErrDocumentExists, mdPath)
	}

	// Lägg till organet i konfigurationen om det saknas
	if !slices.Contains(currentOrg.Body, body) {
		currentOrg.Body = append(currentOrg.Body, body)
		cfg.Foreningar[orgId] = currentOrg
		if err := SaveConfig(cwd, cfg); err != nil {
			return err
		}
	}

	standardText := fmt.Sprintf("---\ntyp: protokoll\ntitle: Protokoll %s\ndatum: %s\ntid: 18:00\nplats: Föreningslokalen\nordforande: Namn Namnsson\nsekreterare: Namn Namnsson\njusterare:\n  - Justerare 1\n---\n\n## Mötets öppnande\n", body, date)

	if err := os.MkdirAll(filepath.Join(basePath, "bilagor"), os.ModePerm); err != nil {
		return fmt.Errorf("could not create directories: %w", err)
	}
	return writeNewFile(mdPath, []byte(standardText))
}

func CreateGuidanceDocuments(cwd string, orgId string, subcategory string, docName string) error {
	if err := ValidateName(orgId, "föreningens kortnamn"); err != nil {
		return err
	}
	base := filepath.Join(cwd, orgId, "Grundakter", "Styrdokument")
	return createGoverningDocument(base, subcategory, docName, "styrdokument")
}

func CreateOtherGoverningDocuments(cwd string, orgId string, category string, docName string) error {
	if err := ValidateName(orgId, "föreningens kortnamn"); err != nil {
		return err
	}
	base := filepath.Join(cwd, orgId, "Grundakter")
	return createGoverningDocument(base, category, docName, "generisk")
}

// ListFODTTemplates returns absolute paths to all .fodt files in .tooling/mallar/fodt/
func ListFODTTemplates(cwd string) []string {
	fodtDir := filepath.Join(cwd, ".tooling", "mallar", "fodt")
	entries, err := os.ReadDir(fodtDir)
	if err != nil {
		return nil
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".fodt") {
			paths = append(paths, filepath.Join(fodtDir, e.Name()))
		}
	}
	return paths
}

// CreateFODTDocument creates a .fodt source file in källorDir.
// templatePath is either "__blank__" (use embedded blank.fodt) or an absolute path to a .fodt template file.
func CreateFODTDocument(källorDir, docName, templatePath string, embeddedFiles embed.FS) error {
	if err := ValidateName(docName, "dokumentets namn"); err != nil {
		return err
	}
	if err := os.MkdirAll(källorDir, os.ModePerm); err != nil {
		return fmt.Errorf("kunde inte skapa källmapp: %w", err)
	}

	destPath := filepath.Join(källorDir, docName+".fodt")

	var data []byte
	var err error
	if templatePath == "__blank__" {
		data, err = embeddedFiles.ReadFile("embeds/blank.fodt")
		if err != nil {
			return fmt.Errorf("kunde inte läsa blank.fodt: %w", err)
		}
	} else {
		data, err = os.ReadFile(templatePath)
		if err != nil {
			return fmt.Errorf("kunde inte öppna mall %s: %w", templatePath, err)
		}
	}
	return writeNewFile(destPath, data)
}

func createGoverningDocument(baseDir string, category string, docName string, docTyp string) error {
	if err := ValidateName(category, "kategorins namn"); err != nil {
		return err
	}
	if err := ValidateName(docName, "dokumentets namn"); err != nil {
		return err
	}

	safeCategory := strings.ReplaceAll(category, " ", "-")
	safeDocName := strings.ReplaceAll(docName, " ", "-")

	var standardText string
	if docTyp == "generisk" {
		standardText = fmt.Sprintf("---\ntyp: generisk\ntitle: %s\n---\n\n## Syfte\nSyftet med detta dokument är...\n", docName)
	} else {
		standardText = fmt.Sprintf("---\ntyp: %s\ntitle: %s\nversion: 1.0\nantagen: ÅÅÅÅ-MM-DD av Styrelsen\n---\n\n## Syfte\nSyftet med detta dokument är...\n", docTyp, docName)
	}
	mdPath := filepath.Join(baseDir, safeCategory, safeDocName, "källor", "document.md")

	if err := os.MkdirAll(filepath.Join(baseDir, safeCategory, safeDocName, "källor"), os.ModePerm); err != nil {
		return fmt.Errorf("kunde inte skapa mappar: %w", err)
	}

	return writeNewFile(mdPath, []byte(standardText))
}
