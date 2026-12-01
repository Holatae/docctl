package seal

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// writeZip skapar ett ZIP-arkiv på zipPath med files. Namnen i arkivet är
// manifestsökvägarna, så att ett uppackat arkiv matchar manifestet exakt.
// Arkivet skrivs först till en temporär fil och flyttas på plats när det är
// komplett, så att ett avbrutet försök aldrig lämnar en halvfärdig ZIP-fil.
func writeZip(files []fileRef, zipPath string) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(zipPath), tempPrefix+"*.zip")
	if err != nil {
		return fmt.Errorf("kunde inte skapa ZIP-filen: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	archive := zip.NewWriter(tmp)
	for _, f := range files {
		if err := addToZip(archive, f); err != nil {
			_ = archive.Close()
			return err
		}
	}
	// Close skriver ZIP-filens central directory, så felet måste kontrolleras.
	if err := archive.Close(); err != nil {
		return fmt.Errorf("kunde inte slutföra ZIP-arkivet: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("kunde inte skriva ZIP-filen: %w", err)
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return fmt.Errorf("kunde inte sätta rättigheter på ZIP-filen: %w", err)
	}
	if err := os.Rename(tmpName, zipPath); err != nil {
		return fmt.Errorf("kunde inte spara ZIP-filen: %w", err)
	}
	return nil
}

func addToZip(archive *zip.Writer, f fileRef) error {
	rel, path := f.Path, f.disk
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("kunde inte läsa %s: %w", rel, err)
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return fmt.Errorf("kunde inte skapa ZIP-header för %s: %w", rel, err)
	}
	// ZIP-specifikationen kräver '/' som separator oavsett OS.
	header.Name = rel
	header.Method = zip.Deflate
	w, err := archive.CreateHeader(header)
	if err != nil {
		return fmt.Errorf("kunde inte lägga till %s i ZIP: %w", rel, err)
	}
	src, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("kunde inte läsa %s: %w", rel, err)
	}
	defer func() { _ = src.Close() }()
	if _, err := io.Copy(w, src); err != nil {
		return fmt.Errorf("kunde inte lägga till %s i ZIP: %w", rel, err)
	}
	return nil
}
