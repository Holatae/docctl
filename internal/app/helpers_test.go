package app

import (
	"archive/zip"
	"docctl/internal/assets"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func setupTestOrg(t *testing.T) (string, string) {
	t.Helper()

	cwd := t.TempDir()
	toolingDir := filepath.Join(cwd, ".tooling")
	err := FirstTimeRun(toolingDir, cwd, assets.Files)
	if err != nil {
		t.Fatalf("Failed to initialize tooling: %s", err)
	}

	id := "TestOrg"
	name := "Test Organization"
	orgNumber := "111111-1111"

	_ = CreateOrganization(cwd, id, name, orgNumber)

	return cwd, id

}

func TestInitialization(t *testing.T) {
	cwd := t.TempDir()

	toolingDir := filepath.Join(cwd, "tooling")

	err := FirstTimeRun(toolingDir, cwd, assets.Files)

	//Verify it works
	if err != nil {
		t.Fatalf("Failed to initialize tooling: %s", err)
	}

	// Verify mallar
	mallarDir := filepath.Join(toolingDir, "mallar")
	if stat, err := os.Stat(mallarDir); os.IsNotExist(err) || !stat.IsDir() {
		t.Errorf("Mallar tooling directory %s does not exist", mallarDir)
	}

	// Verify .gitignore
	gitignorePath := filepath.Join(cwd, ".gitignore")
	gitignoreData, err := os.ReadFile(gitignorePath)
	if err != nil {
		t.Errorf("Failed to read .gitignore: %s", err)
	} else {
		// Förseglade PDF:er måste versionshanteras, annars kan arkivet inte verifieras (#10)
		if strings.Contains(string(gitignoreData), "arkiv/*.pdf") {
			t.Errorf(".gitignore must not ignore arkiv/*.pdf")
		}
		if !strings.Contains(string(gitignoreData), ".keys/") {
			t.Errorf(".gitignore does not contain .keys/")
		}
	}

	// Verify embeds
	unpackedFiles, err := os.ReadDir(mallarDir)
	if err != nil {
		t.Errorf("Failed to read dir: %s", err)
	}
	if len(unpackedFiles) == 0 {
		t.Errorf("Found no unpacked files")
	}

}

func TestCreateFODTDocument(t *testing.T) {
	cwd, _ := setupTestOrg(t)

	källorDir := filepath.Join(cwd, "TestOrg", "Grundakter", "Avtal", "Test-avtal", "källor")
	if err := CreateFODTDocument(källorDir, "document", "__blank__", assets.Files); err != nil {
		t.Fatalf("CreateFODTDocument misslyckades: %v", err)
	}

	fodtPath := filepath.Join(källorDir, "document.fodt")
	if _, err := os.Stat(fodtPath); os.IsNotExist(err) {
		t.Errorf("Saknar .fodt-källfil: %s", fodtPath)
	}

	data, err := os.ReadFile(fodtPath)
	if err != nil {
		t.Fatalf("Kunde inte läsa .fodt-fil: %v", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(string(data)), "<?xml") {
		t.Error("Skapad .fodt-fil är inte giltig XML")
	}
}

func TestAddingOrganization(t *testing.T) {
	cwd, id := setupTestOrg(t)

	expectedFile := filepath.Join(cwd, id, "mallar", id+".typ")
	if _, err := os.Stat(expectedFile); os.IsNotExist(err) {
		t.Errorf("Missing expected file %s", expectedFile)
	}
}

func TestUpdateTemplates(t *testing.T) {
	cwd := t.TempDir()
	toolingDir := filepath.Join(cwd, ".tooling")

	// First initialization
	err := FirstTimeRun(toolingDir, cwd, assets.Files)
	if err != nil {
		t.Fatalf("Failed to initialize tooling: %s", err)
	}

	mallarDir := filepath.Join(toolingDir, "mallar")
	testFilePath := filepath.Join(mallarDir, "router.typ")

	// Modify one of the templates in the destination to see if it gets overwritten
	originalContent, err := os.ReadFile(testFilePath)
	if err != nil {
		t.Fatalf("Failed to read router.typ: %s", err)
	}

	err = os.WriteFile(testFilePath, []byte("MODIFIED_CONTENT_FOR_TESTING"), 0644)
	if err != nil {
		t.Fatalf("Failed to write modified router.typ: %s", err)
	}

	// Now run UpdateTemplates
	err = UpdateTemplates(cwd, assets.Files)
	if err != nil {
		t.Fatalf("Failed to update templates: %s", err)
	}

	// Read content again, it should match the original content
	updatedContent, err := os.ReadFile(testFilePath)
	if err != nil {
		t.Fatalf("Failed to read updated router.typ: %s", err)
	}

	if string(updatedContent) != string(originalContent) {
		t.Errorf("Expected template to be restored to original content, but got: %s", string(updatedContent))
	}
}

func TestLoadConfigHasNoSideEffects(t *testing.T) {
	dir := t.TempDir()
	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Settings.CreateZIP || cfg.Foreningar == nil {
		t.Errorf("Oväntad standardkonfiguration: %+v", cfg)
	}
	if _, err := os.Stat(filepath.Join(dir, ".tooling")); !os.IsNotExist(err) {
		t.Error("LoadConfig skapade .tooling")
	}
}

func TestFirstTimeRunCreatesConfig(t *testing.T) {
	cwd := t.TempDir()
	if err := FirstTimeRun(filepath.Join(cwd, ".tooling"), cwd, assets.Files); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cwd, ".tooling", "config.yaml")); err != nil {
		t.Errorf("config.yaml skapades inte vid init: %v", err)
	}
}

func TestFirstTimeRunPreservesGitignore(t *testing.T) {
	cwd := t.TempDir()
	gitignore := filepath.Join(cwd, ".gitignore")
	if err := os.WriteFile(gitignore, []byte("egen-rad\n.DS_Store"), 0o644); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 2; i++ {
		if err := FirstTimeRun(filepath.Join(cwd, ".tooling"), cwd, assets.Files); err != nil {
			t.Fatal(err)
		}
	}

	data, err := os.ReadFile(gitignore)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if !strings.HasPrefix(s, "egen-rad\n") {
		t.Errorf("Befintlig .gitignore skrevs över:\n%s", s)
	}
	if strings.Count(s, ".DS_Store") != 1 || strings.Count(s, ".keys/") != 1 {
		t.Errorf("Rader dubblerades eller saknas i .gitignore:\n%s", s)
	}
	if strings.Contains(s, "arkiv/*.pdf") {
		t.Error(".gitignore ignorerar förseglade PDF:er")
	}

	attrs, err := os.ReadFile(filepath.Join(cwd, ".gitattributes"))
	if err != nil {
		t.Fatalf(".gitattributes skapades inte: %v", err)
	}
	if strings.Count(string(attrs), "**/arkiv/** -text") != 1 {
		t.Errorf(".gitattributes saknar regel för arkiv/:\n%s", attrs)
	}
}

func TestCreateProtokollDoesNotOverwrite(t *testing.T) {
	cwd, id := setupTestOrg(t)
	if err := CreateProtokoll(cwd, id, "styrelsen", "2025-05-05"); err != nil {
		t.Fatal(err)
	}
	mdPath := filepath.Join(cwd, id, "Årsakter", "2025", "styrelsen", "2025-05-05", "källor", "protokoll.md")
	if err := os.WriteFile(mdPath, []byte("viktigt innehåll"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := CreateProtokoll(cwd, id, "styrelsen", "2025-05-05")
	if !errors.Is(err, ErrDocumentExists) {
		t.Fatalf("Förväntade ErrDocumentExists, fick %v", err)
	}
	data, _ := os.ReadFile(mdPath)
	if string(data) != "viktigt innehåll" {
		t.Error("Befintligt protokoll skrevs över")
	}
}

func TestCreateProtokollUnknownOrg(t *testing.T) {
	cwd, _ := setupTestOrg(t)
	if err := CreateProtokoll(cwd, "FinnsInte", "styrelsen", "2025-05-05"); err == nil {
		t.Fatal("CreateProtokoll borde misslyckas för okänd förening")
	}
	cfg, err := LoadConfig(cwd)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Foreningar["FinnsInte"]; ok {
		t.Error("En tom förening skapades i konfigurationen")
	}
}

func TestCreateGoverningDocumentDoesNotOverwrite(t *testing.T) {
	cwd, id := setupTestOrg(t)
	if err := CreateGuidanceDocuments(cwd, id, "Policyer", "Kommunikation"); err != nil {
		t.Fatal(err)
	}
	if err := CreateGuidanceDocuments(cwd, id, "Policyer", "Kommunikation"); !errors.Is(err, ErrDocumentExists) {
		t.Fatalf("Förväntade ErrDocumentExists, fick %v", err)
	}
	if err := CreateOtherGoverningDocuments(cwd, id, "Avtal", "Hyresavtal"); err != nil {
		t.Fatal(err)
	}
	if err := CreateOtherGoverningDocuments(cwd, id, "Avtal", "Hyresavtal"); !errors.Is(err, ErrDocumentExists) {
		t.Fatalf("Förväntade ErrDocumentExists, fick %v", err)
	}
}

func TestCreateFODTDocumentDoesNotOverwrite(t *testing.T) {
	källorDir := t.TempDir()
	if err := CreateFODTDocument(källorDir, "protokoll", "__blank__", assets.Files); err != nil {
		t.Fatal(err)
	}
	if err := CreateFODTDocument(källorDir, "protokoll", "__blank__", assets.Files); !errors.Is(err, ErrDocumentExists) {
		t.Fatalf("Förväntade ErrDocumentExists, fick %v", err)
	}
}

func TestCopyDir(t *testing.T) {
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "kopia")
	files := map[string]string{
		"a.pdf":         "a",
		"under/b.pdf":   "b",
		"under/c.txt":   "c",
		"Thumbs.db":     "skräp",
		"under/._d.pdf": "skräp",
	}
	for rel, content := range files {
		p := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := copyDir(src, dst); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"a.pdf", "under/b.pdf", "under/c.txt"} {
		data, err := os.ReadFile(filepath.Join(dst, rel))
		if err != nil || string(data) != files[rel] {
			t.Errorf("%s kopierades inte korrekt (err=%v)", rel, err)
		}
	}
	for _, rel := range []string{"Thumbs.db", "under/._d.pdf"} {
		if _, err := os.Stat(filepath.Join(dst, rel)); !os.IsNotExist(err) {
			t.Errorf("Systemfilen %s kopierades", rel)
		}
	}
}

func TestCopyDirFailsOnUnreadableFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root kan läsa alla filer")
	}
	src := t.TempDir()
	p := filepath.Join(src, "låst.pdf")
	if err := os.WriteFile(p, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	if err := copyDir(src, filepath.Join(t.TempDir(), "kopia")); err == nil {
		t.Fatal("copyDir lyckades trots oläsbar fil")
	}
}

func TestCreateZipArchive(t *testing.T) {
	src := t.TempDir()
	for rel, content := range map[string]string{
		"a.pdf":             "a",
		"bilagor/b.pdf":     "b",
		"bilagor/.DS_Store": "skräp",
	} {
		p := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	zipPath := filepath.Join(t.TempDir(), "arkiv.zip")
	if err := CreateZipArchive(src, zipPath); err != nil {
		t.Fatal(err)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("ZIP-arkivet är trasigt: %v", err)
	}
	defer func() { _ = zr.Close() }()

	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	slices.Sort(names)
	want := []string{"a.pdf", "bilagor/b.pdf"}
	if !slices.Equal(names, want) {
		t.Errorf("ZIP innehåller %v, förväntade %v", names, want)
	}
}

func TestCreateZipArchiveReportsErrors(t *testing.T) {
	if err := CreateZipArchive(filepath.Join(t.TempDir(), "finns-inte"), filepath.Join(t.TempDir(), "a.zip")); err == nil {
		t.Fatal("CreateZipArchive borde misslyckas när källmappen saknas")
	}
}
