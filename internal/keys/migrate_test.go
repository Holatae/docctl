package keys

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDefaultDir(t *testing.T) {
	custom := t.TempDir()
	t.Setenv(EnvKeysDir, custom)
	dir, err := DefaultDir()
	if err != nil || dir != custom {
		t.Fatalf("DefaultDir() = %q, %v; ville ha %q", dir, err, custom)
	}

	t.Setenv(EnvKeysDir, "")
	t.Setenv("XDG_CONFIG_HOME", "/tmp/konfig")
	t.Setenv("HOME", "/tmp/hem")
	dir, err = DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	if base, _ := os.UserConfigDir(); dir != filepath.Join(base, "docctl", "keys") {
		t.Errorf("DefaultDir() = %q", dir)
	}
}

func TestMigrateLegacy(t *testing.T) {
	root := t.TempDir()
	store := filepath.Join(t.TempDir(), "keys")
	legacy := LegacyDir(root)
	writeFile(t, filepath.Join(legacy, "MIFF_ABCD1234.asc"), "privat", 0o600)
	writeFile(t, filepath.Join(legacy, "MIFF_ABCD1234_REVOKE.asc"), "återkallelse", 0o600)
	writeFile(t, filepath.Join(legacy, "MIFF_ABCD1234_kontrakt.pdf"), "pdf", 0o644)
	writeFile(t, filepath.Join(legacy, "publika", "MIFF_FFFF.asc"), "publik", 0o644)

	if !HasLegacyKeys(root) {
		t.Fatal("HasLegacyKeys hittade inte nycklarna")
	}
	res, err := MigrateLegacy(root, store)
	if err != nil {
		t.Fatalf("MigrateLegacy: %v", err)
	}
	if len(res.Moved) != 4 || len(res.Skipped) != 0 {
		t.Fatalf("oväntat resultat: %+v", res)
	}
	if got := readFile(t, filepath.Join(store, "MIFF_ABCD1234.asc")); got != "privat" {
		t.Errorf("fel innehåll: %q", got)
	}
	if got := readFile(t, filepath.Join(store, "publika", "MIFF_FFFF.asc")); got != "publik" {
		t.Errorf("fel innehåll: %q", got)
	}
	info, err := os.Stat(filepath.Join(store, "MIFF_ABCD1234_kontrakt.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Errorf("andra användare kan läsa den flyttade filen: %v", info.Mode().Perm())
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf(".keys/ finns kvar efter flytten: %v", err)
	}
	if HasLegacyKeys(root) {
		t.Error("HasLegacyKeys hittar nycklar efter flytten")
	}

	// En andra körning gör ingenting.
	res, err = MigrateLegacy(root, store)
	if err != nil || len(res.Moved)+len(res.Skipped) != 0 {
		t.Errorf("andra körningen: %+v, %v", res, err)
	}
}

func TestMigrateLegacyNeverOverwrites(t *testing.T) {
	root := t.TempDir()
	store := t.TempDir()
	legacy := LegacyDir(root)
	writeFile(t, filepath.Join(legacy, "A_1.asc"), "samma", 0o600)
	writeFile(t, filepath.Join(store, "A_1.asc"), "samma", 0o600)
	writeFile(t, filepath.Join(legacy, "B_2.asc"), "gammal", 0o600)
	writeFile(t, filepath.Join(store, "B_2.asc"), "ny", 0o600)

	res, err := MigrateLegacy(root, store)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Moved) != 1 || res.Moved[0] != "A_1.asc" {
		t.Errorf("Moved = %v", res.Moved)
	}
	if len(res.Skipped) != 1 || res.Skipped[0] != "B_2.asc" {
		t.Errorf("Skipped = %v", res.Skipped)
	}
	if got := readFile(t, filepath.Join(store, "B_2.asc")); got != "ny" {
		t.Errorf("filen i förrådet skrevs över: %q", got)
	}
	if got := readFile(t, filepath.Join(legacy, "B_2.asc")); got != "gammal" {
		t.Errorf("den gamla filen försvann: %q", got)
	}
	if _, err := os.Stat(filepath.Join(legacy, "A_1.asc")); !os.IsNotExist(err) {
		t.Error("en identisk fil togs inte bort från .keys/")
	}
	if !HasLegacyKeys(root) {
		t.Error("filen som inte flyttades räknas inte längre")
	}
}

func TestMigrateLegacyRejectsSymlink(t *testing.T) {
	root := t.TempDir()
	legacy := LegacyDir(root)
	writeFile(t, filepath.Join(root, "utanför.asc"), "x", 0o600)
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "utanför.asc"), filepath.Join(legacy, "L_1.asc")); err != nil {
		t.Skip("symlänkar stöds inte:", err)
	}
	if _, err := MigrateLegacy(root, t.TempDir()); err == nil {
		t.Error("en symlänk flyttades utan fel")
	}
}

func TestMigrateLegacyWithoutLegacyDir(t *testing.T) {
	res, err := MigrateLegacy(t.TempDir(), t.TempDir())
	if err != nil || len(res.Moved)+len(res.Skipped) != 0 {
		t.Fatalf("%+v, %v", res, err)
	}
}

func TestMigrateLegacySameDir(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(LegacyDir(root), "A_1.asc"), "x", 0o600)
	if _, err := MigrateLegacy(root, LegacyDir(root)); err == nil {
		t.Error("flytt till samma katalog godtogs")
	}
}
