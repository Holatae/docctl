package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Holatae/docctl/internal/assets"
	"github.com/Holatae/docctl/internal/keys"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/armor"
)

// ExportPublicKey läser en befintlig nyckelfil och skriver ut den publika delen
// (utan privat nyckelmaterial) till outputPath.
func ExportPublicKey(keyFilePath, outputPath string) error {
	f, err := os.Open(keyFilePath)
	if err != nil {
		return fmt.Errorf("kunde inte öppna nyckelfil: %w", err)
	}
	defer func() { _ = f.Close() }()

	entities, err := openpgp.ReadArmoredKeyRing(f)
	if err != nil || len(entities) == 0 {
		return fmt.Errorf("kunde inte läsa nyckel från %s", keyFilePath)
	}

	out, err := os.OpenFile(outputPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		return fmt.Errorf("kunde inte skapa exportfil: %w", err)
	}
	defer func() { _ = out.Close() }()

	w, err := armor.Encode(out, "PGP PUBLIC KEY BLOCK", nil)
	if err != nil {
		return fmt.Errorf("kunde inte skapa armor-writer: %w", err)
	}
	if err := entities[0].Serialize(w); err != nil {
		_ = w.Close()
		return fmt.Errorf("kunde inte serialisera publik nyckel: %w", err)
	}
	return w.Close()
}

type typstInput struct{ key, value string }

// keyContractInputs returnerar fälten i nyckelkontraktet. De skickas som data
// (sys.inputs) i stället för att klistras in i Typst-koden, så att tecken som
// ", ], # eller @ aldrig tolkas som kod.
func keyContractInputs(meta keys.KeyMeta, orgName, orgNumber, keyDirURL string) []typstInput {
	giltigTill := "Inget utgångsdatum"
	if meta.ExpiresAt != nil {
		giltigTill = meta.ExpiresAt.Format("2006-01-02")
	}
	return []typstInput{
		{"org_namn", orgName},
		{"org_nummer", orgNumber},
		{"namn", meta.Name},
		{"etikett", meta.Label},
		{"email", orDash(meta.Email)},
		// Hela fingeravtrycket: ett kort 32-bitars ID går att kollidera.
		{"fingeravtryck", keys.FormatFingerprint(meta.Fingerprint)},
		{"skapad", meta.Created.Format("2006-01-02")},
		{"giltig_till", giltigTill},
		{"nyckel_katalog", keyDirURL},
	}
}

// orDash returnerar "–" för en tom sträng, så att ett tomt fält syns som
// medvetet tomt i kontraktet.
func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "–"
	}
	return s
}

// GenerateKeyContract skapar ett PDF-nyckelkontrakt för den angivna nyckeln.
// Kontraktet sparas som {OrgID}_{FP}_kontrakt.pdf i nyckelförrådet storeDir och
// sökvägen returneras. Mallen hämtas från arbetsytan projectRoot.
func GenerateKeyContract(projectRoot, storeDir string, meta keys.KeyMeta, orgName, orgNumber, keyDirURL string) (string, error) {
	templateData, err := assets.Files.ReadFile("embeds/modul_nyckelkontrakt.typ")
	if err != nil {
		return "", fmt.Errorf("kunde inte läsa kontraktsmall: %w", err)
	}

	inputs := keyContractInputs(meta, orgName, orgNumber, keyDirURL)

	// Mallen måste ligga bredvid karna.typ för att Typst-importen ska fungera.
	// En unik fil gör att samtidiga körningar inte skriver över varandra.
	mallarDir := filepath.Join(projectRoot, ".tooling", "mallar")
	tmp, err := os.CreateTemp(mallarDir, "kontrakt_*.typ")
	if err != nil {
		return "", fmt.Errorf("kunde inte skapa tillfällig kontraktsfil: %w", err)
	}
	tempPath := tmp.Name()
	defer func() { _ = os.Remove(tempPath) }()
	if _, err := tmp.Write(templateData); err != nil {
		_ = tmp.Close()
		return "", fmt.Errorf("kunde inte skriva tillfällig kontraktsfil: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("kunde inte skriva tillfällig kontraktsfil: %w", err)
	}

	if err := os.MkdirAll(storeDir, 0o700); err != nil {
		return "", fmt.Errorf("kunde inte skapa nyckelförrådet: %w", err)
	}
	outputPath := filepath.Join(storeDir,
		fmt.Sprintf("%s_%s_kontrakt.pdf", meta.OrgID, meta.ShortFP))

	args := []string{"compile"}
	for _, in := range inputs {
		args = append(args, "--input", in.key+"="+in.value)
	}
	args = append(args, tempPath, outputPath)
	if err := RunCmd("typst", args...); err != nil {
		return "", fmt.Errorf("kunde inte kompilera nyckelkontrakt: %w", err)
	}

	return outputPath, nil
}
