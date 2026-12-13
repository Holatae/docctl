package keys

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// MigrationResult beskriver en flytt av nyckelförrådet.
type MigrationResult struct {
	// Moved är filerna som flyttades, relativt förrådet.
	Moved []string
	// Skipped är filer som inte flyttades eftersom en annan fil med samma
	// namn redan fanns i det nya förrådet. De ligger kvar på den gamla
	// platsen.
	Skipped []string
}

// HasLegacyKeys rapporterar om arbetsytan projectRoot har nycklar på den
// gamla platsen (.keys/).
func HasLegacyKeys(projectRoot string) bool {
	found := false
	_ = filepath.WalkDir(LegacyDir(projectRoot), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() && filepath.Ext(path) == ".asc" {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// MigrateLegacy flyttar alla filer i arbetsytans gamla nyckelkatalog
// (projectRoot/.keys) till nyckelförrådet storeDir och behåller
// undermapparna. En fil som redan finns i förrådet skrivs aldrig över: är
// innehållet identiskt tas den gamla filen bort, annars ligger den kvar och
// rapporteras i Skipped. Tomma mappar på den gamla platsen tas bort.
func MigrateLegacy(projectRoot, storeDir string) (MigrationResult, error) {
	var res MigrationResult
	legacy := LegacyDir(projectRoot)
	if _, err := os.Stat(legacy); errors.Is(err, os.ErrNotExist) {
		return res, nil
	}
	legacyAbs, err := filepath.Abs(legacy)
	if err != nil {
		return res, err
	}
	storeAbs, err := filepath.Abs(storeDir)
	if err != nil {
		return res, err
	}
	if legacyAbs == storeAbs {
		return res, errors.New("nyckelförrådet är redan arbetsytans .keys/")
	}
	if err := os.MkdirAll(storeAbs, 0o700); err != nil {
		return res, fmt.Errorf("kunde inte skapa nyckelförrådet: %w", err)
	}

	var dirs []string
	err = filepath.WalkDir(legacyAbs, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("kunde inte läsa %s: %w", path, err)
		}
		rel, err := filepath.Rel(legacyAbs, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if rel != "." {
				dirs = append(dirs, path)
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s är ingen vanlig fil, flytta den för hand", path)
		}
		moved, err := moveFile(path, filepath.Join(storeAbs, rel))
		if err != nil {
			return err
		}
		if moved {
			res.Moved = append(res.Moved, filepath.ToSlash(rel))
		} else {
			res.Skipped = append(res.Skipped, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return res, err
	}

	// Ta bort tomma mappar, djupast först.
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
	}
	_ = os.Remove(legacyAbs)
	return res, nil
}

// moveFile flyttar src till dst utan att skriva över dst. Finns dst med
// samma innehåll tas src bort och flytten räknas som gjord. Finns dst med
// annat innehåll returneras false och src ligger kvar.
func moveFile(src, dst string) (bool, error) {
	data, err := os.ReadFile(src)
	if err != nil {
		return false, fmt.Errorf("kunde inte läsa %s: %w", src, err)
	}
	if existing, err := os.ReadFile(dst); err == nil {
		if !bytes.Equal(existing, data) {
			return false, nil
		}
		return true, os.Remove(src)
	}
	info, err := os.Stat(src)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return false, fmt.Errorf("kunde inte skapa %s: %w", filepath.Dir(dst), err)
	}
	// Kopiera i stället för os.Rename, så att flytten fungerar mellan
	// filsystem. O_EXCL ser till att inget skrivs över.
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()&0o700)
	if err != nil {
		return false, fmt.Errorf("kunde inte skapa %s: %w", dst, err)
	}
	if _, err := io.Copy(out, bytes.NewReader(data)); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return false, fmt.Errorf("kunde inte skriva %s: %w", dst, err)
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return false, fmt.Errorf("kunde inte skriva %s: %w", dst, err)
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(dst)
		return false, fmt.Errorf("kunde inte skriva %s: %w", dst, err)
	}
	if err := os.Remove(src); err != nil {
		return true, fmt.Errorf("%s kopierades men den gamla filen kunde inte tas bort: %w", src, err)
	}
	return true, nil
}
