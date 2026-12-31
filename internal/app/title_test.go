package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func checkTitle(t *testing.T, path, want string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	start, ok := strings.CutPrefix(string(data), "---\n")
	if !ok {
		t.Fatalf("%s: saknar inledande ---", path)
	}
	header, _, ok := strings.Cut(start, "\n---\n")
	if !ok {
		t.Fatalf("%s: saknar avslutande ---", path)
	}
	var fields map[string]any
	if err := yaml.Unmarshal([]byte(header), &fields); err != nil {
		t.Fatalf("%s: ogiltig YAML: %v", path, err)
	}
	if got := fields["title"]; got != want {
		t.Errorf("%s: title = %#v, vill ha %q", path, got, want)
	}
}

func TestDocumentTitlesRoundTripAsYAMLStrings(t *testing.T) {
	cwd, id := setupTestOrg(t)
	for _, name := range []string{"Motion #3", "[Förslag]", "'Årsmöte'", "!Viktigt", "true", "2025-05-05"} {
		t.Run(name, func(t *testing.T) {
			dir := strings.ReplaceAll(name, " ", "-")
			if err := CreateGuidanceDocuments(cwd, id, "Policyer", name); err != nil {
				t.Fatal(err)
			}
			checkTitle(t, filepath.Join(cwd, id, "Grundakter", "Styrdokument", "Policyer", dir, "källor", "document.md"), name)

			if err := CreateOtherGoverningDocuments(cwd, id, "Avtal", name); err != nil {
				t.Fatal(err)
			}
			checkTitle(t, filepath.Join(cwd, id, "Grundakter", "Avtal", dir, "källor", "document.md"), name)

			if err := CreateProtokoll(cwd, id, name, "2025-05-05"); err != nil {
				t.Fatal(err)
			}
			checkTitle(t, filepath.Join(cwd, id, "Årsakter", "2025", name, "2025-05-05", "källor", "protokoll.md"), "Protokoll "+name)
		})
	}
}
