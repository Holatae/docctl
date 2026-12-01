package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// doBuild generates document in multiple formats (PDF, HTML, DOCX)
// from source files in pathToSources.
// force: forces the rebuilding of the documents even if the archive is Sealed
func DoBuild(pathToSources string, force bool) (err error) {
	kallorDir, err := filepath.Abs(pathToSources)
	if err != nil {
		return fmt.Errorf("ogiltig sökväg %s: %w", pathToSources, err)
	}
	motesDir := filepath.Dir(kallorDir)
	arkivDir := filepath.Join(motesDir, "arkiv")
	sigPath := filepath.Join(arkivDir, "ATTESTATION.md.sig")

	sealed := false
	if _, err := os.Stat(sigPath); err == nil {
		if !force {
			return fmt.Errorf("❌ AVSLAGET: Arkivet är förseglat! Använd --force för att skriva över")
		}
		sealed = true
	}

	projRoot := findProjRoot(kallorDir)
	if projRoot == "" {
		return fmt.Errorf("❌ Hittade inte rot-mappen (.tooling)!")
	}

	// Räkna ut Orgname
	relPath, err := filepath.Rel(projRoot, kallorDir)
	if err != nil {
		return fmt.Errorf("couldn't get relative path of kallor: %v", err)
	}

	orgName := strings.Split(relPath, string(filepath.Separator))[0]

	orgMallPath := filepath.Join(projRoot, orgName, "mallar", orgName+".typ")
	pandocTemplate := filepath.Join(projRoot, ".tooling", "mallar", "pandoc_klister.typ")

	sourceFile, err := findSourceFile(kallorDir)
	if err != nil {
		return err
	}
	var mdFile, fodtFile string
	if strings.HasSuffix(sourceFile, ".fodt") {
		fodtFile = sourceFile
	} else {
		mdFile = sourceFile
	}
	baseName := strings.TrimSuffix(filepath.Base(sourceFile), filepath.Ext(sourceFile))

	// Töm arkiv/ före varje bygge så att inaktuella filer (gamla källnamn,
	// borttagna bilagor, filer från ett annat källformat) aldrig förseglas.
	if sealed {
		fmt.Println("⚠️ FORCE aktivt: Raderar gamla manifest och signaturer...")
	}
	if err := os.RemoveAll(arkivDir); err != nil {
		return fmt.Errorf("could not remove arkiv directory: %w", err)
	}
	if err := os.MkdirAll(arkivDir, 0o755); err != nil {
		return fmt.Errorf("could not create arkiv directory: %w", err)
	}

	// Kopiera bilagor innan bygget så att typst/pandoc hittar dem via relativa sökvägar
	bilagorSrc := filepath.Join(kallorDir, "bilagor")
	bilagorDest := filepath.Join(arkivDir, "bilagor")
	if stat, err := os.Stat(bilagorSrc); err == nil && stat.IsDir() {
		if err := copyDir(bilagorSrc, bilagorDest); err != nil {
			return fmt.Errorf("kunde inte kopiera bilagor: %w", err)
		}
	}

	fmt.Printf("🔄 Bygger dokument för %s...\n", orgName)

	if fodtFile != "" {
		return buildFODT(fodtFile, baseName, arkivDir)
	}

	// Markdown → Typst → PDF/A + HTML + DOCX
	if stat, err := os.Stat(pandocTemplate); os.IsNotExist(err) || stat.Size() == 0 {
		return fmt.Errorf("❌ KATASTROF: Mallen finns inte på disken (eller är tom)!\nFörväntad sökväg: %s", pandocTemplate)
	}

	relMallPath, _ := filepath.Rel(arkivDir, orgMallPath)

	// Bibliografi: leta i källorDir, fallback till .tooling/references.bib
	bibArgs := findBibArgs(kallorDir, projRoot)
	cslArgs := findCSLArgs(kallorDir, projRoot)

	tempTypst := filepath.Join(arkivDir, baseName+"_temp.typ")
	pandocArgs := append([]string{mdFile, "-t", "typst", "-o", tempTypst, "--template", pandocTemplate, "-V", "org_mall=" + relMallPath, "--citeproc"}, bibArgs...)
	pandocArgs = append(pandocArgs, cslArgs...)
	if err := RunCmd("pandoc", pandocArgs...); err != nil {
		return fmt.Errorf("pandoc misslyckades %w", err)
	}

	pdfOut := filepath.Join(arkivDir, baseName+".pdf")
	if err := RunCmd("typst", "compile", "--root", projRoot, "--pdf-standard", "a-2b", tempTypst, pdfOut); err != nil {
		return fmt.Errorf("typst failed to compile: %w", err)
	}
	_ = os.Remove(tempTypst)

	htmlArgs := append([]string{mdFile, "-o", filepath.Join(arkivDir, baseName+".html"), "--standalone", "--citeproc"}, bibArgs...)
	htmlArgs = append(htmlArgs, cslArgs...)
	if err := RunCmd("pandoc", htmlArgs...); err != nil {
		return fmt.Errorf("pandoc failed to compile (HTML): %w", err)
	}

	docxArgs := append([]string{mdFile, "-o", filepath.Join(arkivDir, baseName+".docx"), "--citeproc"}, bibArgs...)
	docxArgs = append(docxArgs, cslArgs...)
	if err := RunCmd("pandoc", docxArgs...); err != nil {
		return fmt.Errorf("pandoc failed to compile (DOCX): %w", err)
	}

	fmt.Println("✅ Klart! Output: ", arkivDir)
	return nil
}

// buildFODT converts a .fodt source file to PDF/A-2b (via LibreOffice) and HTML (via pandoc),
// then copies the .fodt itself into arkivDir.
func buildFODT(fodtFile, baseName, arkivDir string) error {
	if _, err := exec.LookPath("libreoffice"); err != nil {
		return fmt.Errorf("❌ LibreOffice hittades inte på PATH — krävs för att bygga FODT-dokument")
	}

	// PDF/A-2b via LibreOffice
	if err := RunCmd("libreoffice", "--headless",
		"--convert-to", "pdf:writer_pdf_Export:SelectPdfVersion=2,EmbedStandardFonts=true",
		"--outdir", arkivDir,
		fodtFile,
	); err != nil {
		return fmt.Errorf("libreoffice misslyckades med PDF-export: %w", err)
	}

	// Verify that LibreOffice produced the expected filename (it uses the source basename)
	// LibreOffice names the output after the source file, so rename if needed
	expectedPDF := filepath.Join(arkivDir, baseName+".pdf")
	if _, err := os.Stat(expectedPDF); os.IsNotExist(err) {
		return fmt.Errorf("❌ LibreOffice producerade ingen PDF på förväntad sökväg: %s", expectedPDF)
	}

	// HTML via pandoc: pandoc's ODF-läsare kräver zip-baserad .odt, inte flat XML.
	// Konvertera FODT → temp ODT med LibreOffice, kör sedan pandoc på ODT-filen.
	tmpDir, err := os.MkdirTemp("", "docctl-fodt-*")
	if err != nil {
		return fmt.Errorf("kunde inte skapa temporär katalog: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	if err := RunCmd("libreoffice", "--headless",
		"--convert-to", "odt",
		"--outdir", tmpDir,
		fodtFile,
	); err != nil {
		return fmt.Errorf("libreoffice misslyckades med ODT-konvertering: %w", err)
	}

	tmpODT := filepath.Join(tmpDir, baseName+".odt")
	htmlOut := filepath.Join(arkivDir, baseName+".html")
	if err := RunCmd("pandoc", tmpODT, "-o", htmlOut, "--standalone"); err != nil {
		return fmt.Errorf("pandoc misslyckades med HTML-export: %w", err)
	}

	// Kopiera .fodt till arkiv
	fodtDest := filepath.Join(arkivDir, baseName+".fodt")
	src, err := os.Open(fodtFile)
	if err != nil {
		return fmt.Errorf("kunde inte öppna källfil: %w", err)
	}
	defer func() { _ = src.Close() }()
	dst, err := os.Create(fodtDest)
	if err != nil {
		return fmt.Errorf("kunde inte skapa arkivfil: %w", err)
	}
	defer func() { _ = dst.Close() }()
	if _, err := copyFile(src, dst); err != nil {
		return fmt.Errorf("kunde inte kopiera .fodt till arkiv: %w", err)
	}

	fmt.Println("✅ Klart! Output: ", arkivDir)
	return nil
}

// findSourceFile returnerar den enda källfilen (.md eller .fodt) i kallorDir.
// Finns ingen, eller fler än en, returneras ett fel i stället för att en fil
// väljs tyst.
func findSourceFile(kallorDir string) (string, error) {
	entries, err := os.ReadDir(kallorDir)
	if err != nil {
		return "", fmt.Errorf("kunde inte läsa källmappen %s: %w", kallorDir, err)
	}
	var candidates []string
	for _, e := range entries {
		if e.IsDir() || isSystemFile(e.Name()) {
			continue
		}
		name := e.Name()
		if (strings.HasSuffix(name, ".md") && name != "ATTESTATION.md") || strings.HasSuffix(name, ".fodt") {
			candidates = append(candidates, name)
		}
	}
	switch len(candidates) {
	case 0:
		return "", fmt.Errorf("hittade varken .md- eller .fodt-fil i \"källor\"")
	case 1:
		return filepath.Join(kallorDir, candidates[0]), nil
	default:
		return "", fmt.Errorf("❌ Hittade flera källfiler i \"källor\": %s. Det får bara finnas en .md- eller .fodt-fil per dokument", strings.Join(candidates, ", "))
	}
}

func copyFile(src, dst *os.File) (int64, error) {
	return dst.ReadFrom(src)
}

// findBibArgs returnerar --bibliography-flaggor för alla .bib-filer i källorDir.
// Fallback: .tooling/references.bib på projektnivå.
func findBibArgs(kallorDir, projRoot string) []string {
	bibs, _ := filepath.Glob(filepath.Join(kallorDir, "*.bib"))
	if len(bibs) == 0 {
		global := filepath.Join(projRoot, ".tooling", "references.bib")
		if _, err := os.Stat(global); err == nil {
			bibs = []string{global}
		}
	}
	var args []string
	for _, b := range bibs {
		args = append(args, "--bibliography", b)
	}
	return args
}

// findCSLArgs returnerar en --csl-flagga om en .csl-fil hittas i källorDir
// eller i .tooling/mallar/.
func findCSLArgs(kallorDir, projRoot string) []string {
	csls, _ := filepath.Glob(filepath.Join(kallorDir, "*.csl"))
	if len(csls) == 0 {
		csls, _ = filepath.Glob(filepath.Join(projRoot, ".tooling", "mallar", "*.csl"))
	}
	if len(csls) > 0 {
		return []string{"--csl", csls[0]}
	}
	return nil
}
