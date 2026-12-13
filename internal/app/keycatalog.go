package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/tabwriter"

	"github.com/Holatae/docctl/internal/keys"
)

// ImportSignerKey importerar en annan persons publika nyckel till
// nyckelförrådet storeDir för föreningen orgID, så att personen kan väljas
// som signerare. Föreningen måste finnas i arbetsytans config.yaml.
func ImportSignerKey(projRoot, storeDir, orgID, path string) (keys.KeyMeta, error) {
	if err := requireOrg(projRoot, orgID); err != nil {
		return keys.KeyMeta{}, err
	}
	meta, err := keys.ImportPublicKey(storeDir, orgID, path)
	if err != nil {
		return keys.KeyMeta{}, fmt.Errorf("kunde inte importera nyckeln: %w", err)
	}
	return meta, nil
}

// ListSignerKeys skriver en tabell över de nycklar i storeDir som kan
// väljas som signerare för orgID (tomt betyder alla föreningar) till w.
func ListSignerKeys(projRoot, storeDir, orgID string, w io.Writer) error {
	if orgID != "" {
		if err := requireOrg(projRoot, orgID); err != nil {
			return err
		}
	}
	list, err := keys.ListSignerKeys(storeDir, orgID)
	if err != nil {
		return fmt.Errorf("kunde inte läsa nyckelkatalogen: %w", err)
	}
	if len(list) == 0 {
		_, err := fmt.Fprintln(w, "Inga nycklar hittades. Skapa en egen i TUI:t eller importera andras med 'docctl key import'.")
		return err
	}

	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "FÖRENING\tNAMN\tE-POST\tTYP\tGILTIG TILL\tFINGERAVTRYCK")
	for _, k := range list {
		typ := "importerad"
		if k.Own {
			typ = "egen"
		}
		expires := "–"
		if k.ExpiresAt != nil {
			expires = k.ExpiresAt.Format("2006-01-02")
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			k.OrgID, k.Name, k.Email, typ, expires, keys.FormatFingerprint(k.Fingerprint))
	}
	return tw.Flush()
}

// ExportOwnPublicKey skriver den publika delen av en egen nyckel, vald med
// hela fingeravtrycket, till w. Den kan sedan skickas till den som förbereder
// en signering.
func ExportOwnPublicKey(storeDir, fingerprint string, w io.Writer) error {
	fp, err := keys.NormalizeFingerprint(fingerprint)
	if err != nil {
		return err
	}
	list, err := keys.ListSignerKeys(storeDir, "")
	if err != nil {
		return fmt.Errorf("kunde inte läsa nyckelkatalogen: %w", err)
	}
	for _, k := range list {
		if k.Fingerprint != fp {
			continue
		}
		if !k.Own {
			return fmt.Errorf("nyckeln %s är importerad, inte din egen", keys.FormatFingerprint(fp))
		}
		pub, err := keys.PublicKeyArmored(k.FilePath)
		if err != nil {
			return err
		}
		_, err = w.Write(pub)
		return err
	}
	return fmt.Errorf("hittar ingen egen nyckel med fingeravtrycket %s", keys.FormatFingerprint(fp))
}

// OwnKeyFile returnerar sökvägen till den egna privata nyckeln med det
// fullständiga fingeravtrycket fingerprint.
func OwnKeyFile(storeDir, fingerprint string) (string, error) {
	fp, err := keys.NormalizeFingerprint(fingerprint)
	if err != nil {
		return "", err
	}
	list, err := keys.ListSignerKeys(storeDir, "")
	if err != nil {
		return "", fmt.Errorf("kunde inte läsa nyckelkatalogen: %w", err)
	}
	for _, k := range list {
		if k.Fingerprint == fp && k.Own {
			return k.FilePath, nil
		}
	}
	return "", fmt.Errorf("hittar ingen egen nyckel med fingeravtrycket %s", keys.FormatFingerprint(fp))
}

// LegacyKeysHint returnerar en uppmaning att flytta nycklarna om arbetsytan
// projRoot har nycklar på den gamla platsen (.keys/), annars "".
func LegacyKeysHint(projRoot, storeDir string) string {
	if projRoot == "" || !keys.HasLegacyKeys(projRoot) {
		return ""
	}
	return fmt.Sprintf("⚠️  Arbetsytan har nycklar i %s. Nycklarna ligger numera utanför arbetsytan, i %s, så att de inte följer med när arbetsytan synkas eller delas. Flytta dem med 'docctl key migrate'.",
		keys.LegacyDir(projRoot), storeDir)
}

// MigrateKeys flyttar nycklarna från arbetsytans .keys/ till storeDir och
// skriver vad som hände till w.
func MigrateKeys(projRoot, storeDir string, w io.Writer) error {
	res, err := keys.MigrateLegacy(projRoot, storeDir)
	if err != nil {
		return fmt.Errorf("kunde inte flytta nycklarna: %w", err)
	}
	if len(res.Moved) == 0 && len(res.Skipped) == 0 {
		_, err := fmt.Fprintf(w, "Det finns inga nycklar att flytta i %s.\n", keys.LegacyDir(projRoot))
		return err
	}
	for _, f := range res.Moved {
		_, _ = fmt.Fprintf(w, "   -> %s\n", f)
	}
	_, _ = fmt.Fprintf(w, "✅ Flyttade %d filer till %s\n", len(res.Moved), storeDir)
	if len(res.Skipped) > 0 {
		_, _ = fmt.Fprintf(w, "⚠️  %d filer finns redan med annat innehåll i nyckelförrådet och ligger kvar i %s:\n", len(res.Skipped), keys.LegacyDir(projRoot))
		for _, f := range res.Skipped {
			_, _ = fmt.Fprintf(w, "   - %s\n", f)
		}
	}
	return nil
}

// requireOrg kontrollerar att orgID är giltigt och finns i config.yaml.
func requireOrg(projRoot, orgID string) error {
	if err := ValidateOrgID(orgID); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(projRoot, ".tooling")); errors.Is(err, os.ErrNotExist) {
		return errors.New("hittar inget docctl-arbetsutrymme här (.tooling saknas), kör 'docctl init' först")
	}
	cfg, err := LoadConfig(projRoot)
	if err != nil {
		return err
	}
	if _, ok := cfg.Foreningar[orgID]; !ok {
		return fmt.Errorf("föreningen %q finns inte i config.yaml", orgID)
	}
	return nil
}
