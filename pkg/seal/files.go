package seal

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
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

// fileRef är en fil i den förseglade mappen.
type fileRef struct {
	// Path är sökvägen i manifestet: relativ, med '/' och i Unicode NFC.
	Path string
	// disk är filens faktiska sökväg på disken.
	disk string
}

// ValidatePath kontrollerar att rel är en giltig sökväg i ett manifest:
// relativ, med '/' som separator, i Unicode NFC och utan tomma segment,
// "." eller "..", omvända snedstreck eller kontrolltecken.
func ValidatePath(rel string) error {
	if rel == "" {
		return errors.New("tom sökväg")
	}
	if !utf8.ValidString(rel) {
		return fmt.Errorf("sökvägen %q är inte giltig UTF-8", rel)
	}
	if !norm.NFC.IsNormalString(rel) {
		return fmt.Errorf("sökvägen %q är inte i Unicode NFC", rel)
	}
	for _, r := range rel {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("sökvägen %q innehåller ett kontrolltecken (t.ex. radbrytning)", rel)
		}
		if r == '\\' {
			return fmt.Errorf("sökvägen %q innehåller ett omvänt snedstreck", rel)
		}
	}
	for _, seg := range strings.Split(rel, "/") {
		switch seg {
		case "":
			return fmt.Errorf("sökvägen %q är absolut eller har tomma segment", rel)
		case ".", "..":
			return fmt.Errorf("sökvägen %q innehåller %q", rel, seg)
		}
	}
	return nil
}

// collectFiles returnerar alla filer i dir som ska ingå i manifestet,
// sorterade på manifestsökväg. Förseglingsfilerna i roten och systemfiler
// utesluts, liksom allt som exclude returnerar true för. Fel vid läsning,
// symlänkar, specialfiler och filnamn som inte kan skrivas i manifestet
// avbryter insamlingen så att inga filer utelämnas tyst.
func collectFiles(dir string, exclude func(rel string) bool) ([]fileRef, error) {
	var files []fileRef
	seen := map[string]string{}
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
		// Manifestet använder alltid '/' och NFC, så att samma arkiv får samma
		// sökvägar oavsett om det förseglas på Windows, macOS eller Linux.
		rel = norm.NFC.String(filepath.ToSlash(rel))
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
		if err := ValidatePath(rel); err != nil {
			return fmt.Errorf("filnamnet kan inte förseglas: %w", err)
		}
		if other, dup := seen[rel]; dup {
			return fmt.Errorf("filerna %s och %s har samma namn efter Unicode-normalisering", other, path)
		}
		seen[rel] = path
		files = append(files, fileRef{Path: rel, disk: path})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}
