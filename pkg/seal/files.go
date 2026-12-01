package seal

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// IsSystemFile rapporterar om ett filnamn är en operativsystemsartefakt
// (.DS_Store, Thumbs.db, desktop.ini, AppleDouble-filer) som aldrig ska ingå
// i ett manifest eller arkivpaket.
func IsSystemFile(name string) bool {
	switch name {
	case ".DS_Store", "Thumbs.db", "desktop.ini":
		return true
	}
	return strings.HasPrefix(name, "._")
}

// isSealFile rapporterar om rel (med '/') är en av förseglingens egna filer
// i arkivroten, eller en temporär fil från en pågående försegling.
func isSealFile(rel string) bool {
	switch rel {
	case ManifestName, SignatureName, TimestampName, PublicKeyName:
		return true
	}
	return !strings.Contains(rel, "/") && strings.HasPrefix(rel, tempPrefix)
}

// HashFile returnerar SHA-256 för filen som hex med gemener.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func hashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// collectFiles returnerar de relativa sökvägarna (med '/') till alla filer i
// dir som ska ingå i manifestet, sorterade. Förseglingsfilerna i roten och
// systemfiler utesluts, liksom allt som exclude returnerar true för. Fel vid
// läsning, symlänkar och specialfiler avbryter insamlingen så att inga filer
// utelämnas tyst.
func collectFiles(dir string, exclude func(rel string) bool) ([]string, error) {
	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("kunde inte läsa %s: %w", path, err)
		}
		if path == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return fmt.Errorf("kunde inte beräkna relativ sökväg för %s: %w", path, err)
		}
		rel = filepath.ToSlash(rel)
		if IsSystemFile(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if exclude != nil && exclude(rel) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if isSealFile(rel) {
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("arkivet innehåller en symbolisk länk (%s), ersätt den med en riktig fil innan försegling", rel)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("arkivet innehåller en fil som inte är en vanlig fil (%s)", rel)
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}
