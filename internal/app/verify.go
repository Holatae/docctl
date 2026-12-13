package app

import (
	"errors"
	"fmt"
	"io"
	"math"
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
	// NoZIPLimits stänger av säkerhetsgränserna för ZIP-arkiv
	// (seal.ZIPLimits). Bara för arkiv från en källa man litar på.
	NoZIPLimits bool
	// Strict kräver att resultatet är godkänt. Utan Strict godtas ett
	// oförändrat och korrekt signerat arkiv även när signeraren inte är
	// kontrollerad mot en betrodd källa.
	Strict bool
}

// ErrVerificationFailed returneras av DoVerify när arkivet inte godkänns.
var ErrVerificationFailed = errors.New("❌ Verifieringen misslyckades")

// ErrVerificationIndeterminate returneras av DoVerify med Strict när
// resultatet inte kan fastställas, t.ex. för att signeraren inte är
// kontrollerad mot en betrodd källa.
var ErrVerificationIndeterminate = errors.New("❔ Verifieringen kunde inte fastställas och --strict kräver ett godkänt resultat")

// DoVerify verifierar ett förseglat arkiv och skriver en rapport till w.
// path kan vara arkivmappen, ett ZIP-arkiv, källor-mappen eller mötesmappen.
// ErrVerificationFailed returneras om arkivet inte godkänns, och med
// opts.Strict ErrVerificationIndeterminate om resultatet inte kan fastställas.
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

	if opts.NoZIPLimits {
		sopts.ZIPLimits = seal.ZIPLimits{MaxEntries: math.MaxInt, MaxTotalSize: math.MaxUint64, MaxRatio: math.MaxUint64}
	}

	report, err := seal.Verify(target, sopts)
	if errors.Is(err, seal.ErrZIPLimit) {
		return fmt.Errorf("❌ %w. Packa upp arkivet och verifiera mappen, eller kör med --no-zip-limits om du litar på källan", err)
	}
	if err != nil {
		return fmt.Errorf("❌ %w", err)
	}
	printReport(w, report)
	if !report.OK() {
		return ErrVerificationFailed
	}
	if opts.Strict && report.Outcome() != seal.OutcomePassed {
		return ErrVerificationIndeterminate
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

// checkLabels är kontrollernas namn i rapporten.
var checkLabels = map[seal.CheckID]string{
	seal.CheckIntegrity:    "Dokumentintegritet",
	seal.CheckSignature:    "Signatur",
	seal.CheckKey:          "Nyckelns giltighet",
	seal.CheckIdentity:     "Signerarens identitet",
	seal.CheckRequirements: "Alla har signerat",
	seal.CheckTimestamp:    "Tidsbevis",
}

func outcomeIcon(o seal.Outcome) string {
	switch o {
	case seal.OutcomePassed:
		return "✅"
	case seal.OutcomeFailed:
		return "❌"
	}
	return "❔"
}

func printReport(w io.Writer, r *seal.Report) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format+"\n", args...) }

	p("🔍 Verifierar %s", r.Source)

	p("")
	p("Kontroller")
	shown := map[string]bool{}
	for _, c := range r.Checks {
		label := checkLabels[c.ID]
		detail := ""
		switch {
		case c.ID == seal.CheckIntegrity && c.Outcome == seal.OutcomePassed:
			detail = fmt.Sprintf("%d filer stämmer med manifestet", r.FilesOK)
		case c.ID == seal.CheckSignature && c.Outcome == seal.OutcomePassed && !r.SignedAt.IsZero():
			detail = "skapad " + r.SignedAt.Format(time.RFC3339)
		}
		if detail != "" {
			p("  %s %-22s %s", outcomeIcon(c.Outcome), label, detail)
		} else {
			p("  %s %s", outcomeIcon(c.Outcome), label)
		}
		for _, reason := range c.Reasons {
			shown[reason] = true
			p("       %s", reason)
		}
	}
	// Fel som inte hör till någon kontroll ska ändå synas.
	var other []string
	for _, msg := range r.Problems {
		if !shown[msg] {
			other = append(other, msg)
		}
	}
	if len(other) > 0 {
		p("")
		p("Övriga fel")
		for _, msg := range other {
			p("  ❌ %s", msg)
		}
	}

	if r.SignerFingerprint != "" {
		p("")
		p("Signerare")
		p("  %s", FormatFingerprint(r.SignerFingerprint))
		for _, id := range r.SignerIdentities {
			p("  %s", id)
		}
	}
	if len(r.Signers) > 0 {
		p("")
		p("Signerare")
		for _, s := range r.Signers {
			state := string(s.State)
			if s.State == seal.SignerSigned {
				state += " " + s.SignedAt.Format(time.RFC3339)
			}
			p("  %s (%s): %s", s.Name, s.Role, state)
			p("    %s", FormatFingerprint(s.Fingerprint))
			p("    Tidsbevis: %s", s.Timestamp)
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

	if r.TimestampInfo != "" && r.Timestamp == seal.TimestampVerified {
		p("")
		p("Tidsbevis (OpenTimestamps)")
		for _, line := range strings.Split(r.TimestampInfo, "\n") {
			p("  %s", line)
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
	switch r.Outcome() {
	case seal.OutcomePassed:
		p("✅ GODKÄNT: arkivet är oförändrat och signerat av betrodda nycklar.")
	case seal.OutcomeFailed:
		p("❌ UNDERKÄNT: minst en kontroll visar att arkivet är ändrat eller att en")
		p("   signatur eller nyckel inte är giltig.")
	default:
		p("❔ KAN INTE FASTSTÄLLAS: inget fel hittades, men underlaget räcker inte för")
		p("   att godkänna arkivet.")
		if c, ok := r.Check(seal.CheckRequirements); ok && c.Outcome != seal.OutcomePassed {
			p("   Alla signerare har inte signerat än.")
		}
		if c, ok := r.Check(seal.CheckIdentity); ok && c.Outcome == seal.OutcomeIndeterminate && r.OK() {
			p("   Ange --fingerprint med fingeravtrycket från nyckelkontraktet, eller")
			p("   --keyring med betrodda nycklar.")
		}
		if c, ok := r.Check(seal.CheckKey); ok && c.Outcome == seal.OutcomeIndeterminate && r.OK() {
			p("   Nyckeln har återkallats efter signeringen. Ett tidsbevis från före")
			p("   återkallelsen behövs för att bekräfta när signaturen skapades.")
		}
	}
}
