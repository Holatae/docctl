package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Holatae/docctl/pkg/seal"
)

// VerifyOptions styr DoVerify.
type VerifyOptions struct {
	// Fingerprints är betrodda fullständiga fingeravtryck.
	Fingerprints []string
	// KeyringPath är en fil med betrodda publika nycklar.
	KeyringPath string
	// OTS kontrollerar OpenTimestamps-stämpeln om ots finns.
	OTS bool
}

// ErrVerificationFailed returneras av DoVerify när arkivet inte godkänns.
var ErrVerificationFailed = errors.New("❌ Verifieringen misslyckades")

// DoVerify verifierar ett förseglat arkiv och skriver en rapport till w.
// path kan vara arkivmappen, ett ZIP-arkiv, källor-mappen eller mötesmappen.
// Ett fel returneras om arkivet inte godkänns.
func DoVerify(path string, opts VerifyOptions, w io.Writer) error {
	target, err := resolveArchive(path)
	if err != nil {
		return err
	}

	sopts := seal.VerifyOptions{TrustedFingerprints: opts.Fingerprints, OTS: opts.OTS}
	if opts.KeyringPath != "" {
		kr, err := seal.ReadKeyring(opts.KeyringPath)
		if err != nil {
			return fmt.Errorf("❌ %w", err)
		}
		if len(kr) == 0 {
			return fmt.Errorf("❌ %s innehåller inga nycklar", opts.KeyringPath)
		}
		sopts.Keyring = kr
	}

	report, err := seal.Verify(target, sopts)
	if err != nil {
		return fmt.Errorf("❌ %w", err)
	}
	printReport(w, report)
	if !report.OK() {
		return ErrVerificationFailed
	}
	return nil
}

// resolveArchive hittar det förseglade arkivet utifrån path. En källor-mapp
// eller en mötesmapp pekar på arkiv-mappen bredvid respektive under sig.
func resolveArchive(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("❌ Hittar inte %s: %w", path, err)
	}
	if !info.IsDir() {
		return path, nil
	}
	if fileExists(filepath.Join(path, seal.ManifestName)) {
		return path, nil
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	candidates := []string{filepath.Join(abs, "arkiv")}
	if filepath.Base(abs) == "källor" {
		candidates = append([]string{filepath.Join(filepath.Dir(abs), "arkiv")}, candidates...)
	}
	for _, c := range candidates {
		if fileExists(filepath.Join(c, seal.ManifestName)) {
			return c, nil
		}
	}
	return "", fmt.Errorf("❌ Hittar inget förseglat arkiv (%s) i %s", seal.ManifestName, path)
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// FormatFingerprint delar upp ett fingeravtryck i grupper om fyra tecken,
// som gpg gör, så att det blir lättare att jämföra för hand.
func FormatFingerprint(fp string) string {
	var groups []string
	for i := 0; i < len(fp); i += 4 {
		end := min(i+4, len(fp))
		groups = append(groups, fp[i:end])
	}
	half := len(groups) / 2
	if len(groups) == 10 {
		return strings.Join(groups[:half], " ") + "  " + strings.Join(groups[half:], " ")
	}
	return strings.Join(groups, " ")
}

func printReport(w io.Writer, r *seal.Report) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }

	p("🔍 Verifierar %s", r.Source)
	p("")
	p("Signatur")
	if r.SignatureValid {
		p("  ✅ Giltig signatur, skapad %s", r.SignedAt.Format(time.RFC3339))
	} else {
		p("  ❌ Signaturen kunde inte godkännas")
	}
	if r.SignerFingerprint != "" {
		p("  Signerare: %s", FormatFingerprint(r.SignerFingerprint))
		for _, id := range r.SignerIdentities {
			p("             %s", id)
		}
		if r.Trusted {
			p("  ✅ Signeraren matchar en betrodd nyckel")
		} else {
			p("  ⚠️  Signeraren är inte kontrollerad mot en betrodd källa")
		}
	}

	if m := r.Manifest; m != nil {
		p("")
		p("Manifest")
		if m.FormatVersion > 0 {
			version := fmt.Sprintf("  Format: version %d", m.FormatVersion)
			if m.Generator != "" {
				version += " (" + m.Generator + ")"
			}
			p("%s", version)
			p("  Förseglat: %s", m.SealedAt.Format(time.RFC3339))
		} else {
			p("  Format: äldre format (version 0)")
		}
		if org := m.Metadata["organization"]; org != "" {
			if nr := m.Metadata["organization-number"]; nr != "" {
				org += " (" + nr + ")"
			}
			p("  Förening: %s", org)
		}
	}

	p("")
	p("Filer")
	p("  ✅ %d filer stämmer med manifestet", r.FilesOK)
	for _, f := range r.Modified {
		p("  ❌ Ändrad: %s", f)
	}
	for _, f := range r.Missing {
		p("  ❌ Saknas: %s", f)
	}
	for _, f := range r.Unexpected {
		p("  ❌ Finns inte i manifestet: %s", f)
	}

	p("")
	p("Tidsstämpel (OpenTimestamps): %s", r.Timestamp)
	if r.TimestampInfo != "" && r.Timestamp == seal.TimestampVerified {
		for _, line := range strings.Split(r.TimestampInfo, "\n") {
			p("  %s", line)
		}
	}

	if len(r.Problems) > 0 {
		p("")
		p("Fel")
		for _, msg := range r.Problems {
			p("  ❌ %s", msg)
		}
	}
	if len(r.Warnings) > 0 {
		p("")
		p("Varningar")
		for _, msg := range r.Warnings {
			p("  ⚠️  %s", msg)
		}
	}

	p("")
	switch {
	case !r.OK():
		p("❌ UNDERKÄNT: arkivet är ändrat eller signaturen är ogiltig.")
	case r.Trusted:
		p("✅ GODKÄNT: arkivet är oförändrat och signerat av en betrodd nyckel.")
	default:
		p("⚠️  GODKÄNT MED FÖRBEHÅLL: arkivet är oförändrat sedan signeringen, men")
		p("   signeraren är inte kontrollerad. Ange --fingerprint med fingeravtrycket")
		p("   från nyckelkontraktet, eller --keyring med betrodda nycklar.")
	}
}
