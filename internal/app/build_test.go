package app

import (
	"fmt"
	"github.com/Holatae/docctl/internal/assets"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestBuildFODT(t *testing.T) {
	if _, err := exec.LookPath("libreoffice"); err != nil {
		t.Skip("libreoffice saknas på PATH — hoppar över FODT-build-test")
	}

	cwd, id := setupTestOrg(t)

	källorDir := filepath.Join(cwd, id, "Årsakter", "2025", "styrelsen", "2025-05-05", "källor")
	arkivDir := filepath.Join(cwd, id, "Årsakter", "2025", "styrelsen", "2025-05-05", "arkiv")

	if err := CreateFODTDocument(källorDir, "protokoll", "__blank__", assets.Files); err != nil {
		t.Fatalf("CreateFODTDocument misslyckades: %v", err)
	}

	if err := DoBuild(källorDir, false); err != nil {
		t.Fatalf("DoBuild misslyckades: %v", err)
	}

	for _, f := range []string{"protokoll.pdf", "protokoll.html", "protokoll.fodt"} {
		if _, err := os.Stat(filepath.Join(arkivDir, f)); os.IsNotExist(err) {
			t.Errorf("Saknar förväntad fil i arkiv: %s", f)
		}
	}
}

func TestBuild(t *testing.T) {
	cwd, id := setupTestOrg(t)

	err := CreateProtokoll(cwd, id, "styrelsen", "2025-05-05")
	if err != nil {
		t.Errorf("Failed to create protokoll: %s", err)
	}

	parentDir := filepath.Join(cwd, id, "Årsakter", "2025", "styrelsen", "2025-05-05")
	pathToSources := filepath.Join(parentDir, "källor")
	archiveDir := filepath.Join(parentDir, "arkiv")

	fmt.Println(pathToSources)

	err = DoBuild(pathToSources, false)
	if err != nil {
		t.Errorf("Failed to build %s: %s", id, err)
	}

	if _, err := os.Stat(filepath.Join(archiveDir, "protokoll.pdf")); os.IsNotExist(err) {
		t.Errorf("Protokoll pdf does not exist")
	}
}

func TestFindSourceFile(t *testing.T) {
	cases := []struct {
		name    string
		files   []string
		want    string
		wantErr bool
	}{
		{"en markdown", []string{"protokoll.md"}, "protokoll.md", false},
		{"en fodt", []string{"protokoll.fodt"}, "protokoll.fodt", false},
		{"ignorerar systemfiler", []string{"._protokoll.md", "protokoll.md"}, "protokoll.md", false},
		{"ingen källa", []string{"anteckning.txt"}, "", true},
		{"fodt och md", []string{"a.fodt", "b.md"}, "", true},
		{"flera md", []string{"anteckningar.md", "protokoll.md"}, "", true},
		{"flera fodt", []string{"a.fodt", "b.fodt"}, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := findSourceFile(dir)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("förväntade fel, fick %s", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Base(got) != tc.want {
				t.Errorf("fick %s, förväntade %s", got, tc.want)
			}
		})
	}
}

func TestBuildRemovesStaleFiles(t *testing.T) {
	for _, tool := range []string{"pandoc", "typst"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s saknas på PATH", tool)
		}
	}
	cwd, id := setupTestOrg(t)
	if err := CreateProtokoll(cwd, id, "styrelsen", "2025-05-05"); err != nil {
		t.Fatal(err)
	}
	parentDir := filepath.Join(cwd, id, "Årsakter", "2025", "styrelsen", "2025-05-05")
	källorDir := filepath.Join(parentDir, "källor")
	arkivDir := filepath.Join(parentDir, "arkiv")

	bilaga := filepath.Join(källorDir, "bilagor", "gammal.pdf")
	if err := os.WriteFile(bilaga, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := DoBuild(källorDir, false); err != nil {
		t.Fatal(err)
	}

	// Byt namn på källan och ta bort bilagan
	if err := os.Rename(filepath.Join(källorDir, "protokoll.md"), filepath.Join(källorDir, "protokoll-2025.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(bilaga); err != nil {
		t.Fatal(err)
	}
	if err := DoBuild(källorDir, false); err != nil {
		t.Fatal(err)
	}

	for _, stale := range []string{"protokoll.pdf", "protokoll.html", "protokoll.docx", "bilagor/gammal.pdf"} {
		if _, err := os.Stat(filepath.Join(arkivDir, stale)); !os.IsNotExist(err) {
			t.Errorf("Inaktuell fil ligger kvar i arkiv/: %s", stale)
		}
	}
	if _, err := os.Stat(filepath.Join(arkivDir, "protokoll-2025.pdf")); err != nil {
		t.Errorf("Ny PDF saknas: %v", err)
	}
}
