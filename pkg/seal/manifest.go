package seal

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FormatVersion är versionen av manifestformatet som Seal skriver. Formatet
// beskrivs i docs/manifest-format.md.
const FormatVersion = 1

// Markörer för de maskinläsbara blocken i manifestet.
const (
	metadataFence = "```docctl-manifest"
	sumsFence     = "```sha256sums"
	closingFence  = "```"
	formatName    = "docctl-manifest"
)

// Nycklar som Seal själv skriver i metadatablocket.
const (
	KeyFormat            = "format"
	KeyFormatVersion     = "format-version"
	KeySealedAt          = "sealed-at"
	KeyGenerator         = "generator"
	KeySignerFingerprint = "signer-fingerprint"
)

var reservedKeys = map[string]bool{
	KeyFormat: true, KeyFormatVersion: true, KeySealedAt: true,
	KeyGenerator: true, KeySignerFingerprint: true,
}

var (
	metadataKeyRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	sumLineRe     = regexp.MustCompile(`^([0-9a-f]{64})  (.+)$`)
)

// MetadataField är ett extra fält i manifestets metadatablock, t.ex.
// förening eller organisationsnummer.
type MetadataField struct {
	// Key består av gemener, siffror och bindestreck.
	Key string
	// Value är en rad text. Radbrytningar ersätts med mellanslag.
	Value string
}

// Manifest är det tolkade innehållet i ett ATTESTATION.md.
type Manifest struct {
	// FormatVersion är manifestets formatversion.
	FormatVersion int
	// SealedAt är förseglingstiden med tidszon.
	SealedAt time.Time
	// Generator är programmet som skrev manifestet, t.ex. "docctl v1.2.0".
	Generator string
	// SignerFingerprint är signerarens fullständiga fingeravtryck enligt
	// manifestet. Det är ett påstående; jämför alltid med signaturen.
	SignerFingerprint string
	// Metadata innehåller alla fält i metadatablocket, även de ovan.
	Metadata map[string]string
	// Files är manifestets filer i den ordning de står.
	Files []FileEntry
}

// buildManifest returnerar innehållet i ATTESTATION.md i formatversion 1.
func buildManifest(entries []FileEntry, sealedAt time.Time, generator, fingerprint string, extra []MetadataField, texts Texts) ([]byte, error) {
	fields := []MetadataField{
		{KeyFormat, formatName},
		{KeyFormatVersion, strconv.Itoa(FormatVersion)},
		{KeySealedAt, sealedAt.Format(time.RFC3339)},
	}
	if generator != "" {
		fields = append(fields, MetadataField{KeyGenerator, generator})
	}
	fields = append(fields, MetadataField{KeySignerFingerprint, fingerprint})

	seen := map[string]bool{}
	for _, f := range extra {
		f.Value = oneLine(f.Value)
		if f.Value == "" {
			continue
		}
		if !metadataKeyRe.MatchString(f.Key) {
			return nil, fmt.Errorf("ogiltig metadatanyckel %q", f.Key)
		}
		if reservedKeys[f.Key] || seen[f.Key] {
			return nil, fmt.Errorf("metadatanyckeln %q får inte anges", f.Key)
		}
		seen[f.Key] = true
		fields = append(fields, f)
	}

	var b bytes.Buffer
	fmt.Fprintf(&b, "# %s\n\n", oneLine(texts.Title))
	b.WriteString(strings.TrimSpace(texts.Attestation) + "\n\n")

	fmt.Fprintf(&b, "## %s\n\n%s\n", oneLine(texts.Metadata), metadataFence)
	for _, f := range fields {
		fmt.Fprintf(&b, "%s: %s\n", f.Key, oneLine(f.Value))
	}
	b.WriteString(closingFence + "\n\n")

	fmt.Fprintf(&b, "## %s\n\n%s\n", oneLine(texts.Contents), sumsFence)
	for _, e := range entries {
		fmt.Fprintf(&b, "%s  %s\n", e.SHA256, e.Path)
	}
	b.WriteString(closingFence + "\n")
	return b.Bytes(), nil
}

// oneLine ersätter radbrytningar och andra kontrolltecken med mellanslag
// och tar bort mellanslag i början och slutet.
func oneLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s))
}

// ParseManifest tolkar ett manifest. Kontrollera alltid signaturen över
// exakt samma bytes innan resultatet används.
func ParseManifest(data []byte) (*Manifest, error) {
	if bytes.Contains(data, []byte("\r")) {
		return nil, errors.New("manifestet innehåller CR-tecken (radslut har troligen konverterats, t.ex. av git)")
	}
	lines := strings.Split(string(data), "\n")
	meta, err := fencedBlock(lines, metadataFence)
	if err != nil {
		return nil, err
	}
	sums, err := fencedBlock(lines, sumsFence)
	if err != nil {
		return nil, err
	}

	m := &Manifest{Metadata: map[string]string{}}
	for _, line := range meta {
		key, value, ok := strings.Cut(line, ": ")
		if !ok || !metadataKeyRe.MatchString(key) {
			return nil, fmt.Errorf("ogiltig metadatarad %q", line)
		}
		if _, dup := m.Metadata[key]; dup {
			return nil, fmt.Errorf("metadatanyckeln %q förekommer flera gånger", key)
		}
		m.Metadata[key] = value
	}
	if m.Metadata[KeyFormat] != formatName {
		return nil, fmt.Errorf("okänt manifestformat %q", m.Metadata[KeyFormat])
	}
	m.FormatVersion, err = strconv.Atoi(m.Metadata[KeyFormatVersion])
	if err != nil {
		return nil, fmt.Errorf("ogiltig formatversion %q", m.Metadata[KeyFormatVersion])
	}
	if m.FormatVersion != FormatVersion {
		return nil, fmt.Errorf("manifestformat version %d stöds inte (den här versionen läser version %d)", m.FormatVersion, FormatVersion)
	}
	m.SealedAt, err = time.Parse(time.RFC3339, m.Metadata[KeySealedAt])
	if err != nil {
		return nil, fmt.Errorf("ogiltig förseglingstid %q", m.Metadata[KeySealedAt])
	}
	m.Generator = m.Metadata[KeyGenerator]
	m.SignerFingerprint = m.Metadata[KeySignerFingerprint]

	m.Files, err = parseSums(sums)
	if err != nil {
		return nil, err
	}
	return m, nil
}

// parseSums tolkar rader i sha256sum-format och kontrollerar att sökvägarna
// är giltiga, unika och sorterade.
func parseSums(lines []string) ([]FileEntry, error) {
	files := make([]FileEntry, 0, len(lines))
	seen := map[string]bool{}
	for _, line := range lines {
		match := sumLineRe.FindStringSubmatch(line)
		if match == nil {
			return nil, fmt.Errorf("ogiltig rad i filförteckningen: %q", line)
		}
		path := match[2]
		if err := ValidatePath(path); err != nil {
			return nil, err
		}
		if seen[path] {
			return nil, fmt.Errorf("sökvägen %q förekommer flera gånger i manifestet", path)
		}
		seen[path] = true
		files = append(files, FileEntry{Path: path, SHA256: match[1]})
	}
	if !sort.SliceIsSorted(files, func(i, j int) bool { return files[i].Path < files[j].Path }) {
		return nil, errors.New("filförteckningen är inte sorterad")
	}
	return files, nil
}

// fencedBlock returnerar raderna mellan open och nästa avslutande ```.
// Blocket måste finnas exakt en gång.
func fencedBlock(lines []string, open string) ([]string, error) {
	start := -1
	for i, line := range lines {
		if line == open {
			if start >= 0 {
				return nil, fmt.Errorf("manifestet innehåller flera %s-block", open)
			}
			start = i
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("manifestet saknar ett %s-block", open)
	}
	for i := start + 1; i < len(lines); i++ {
		if lines[i] == closingFence {
			return lines[start+1 : i], nil
		}
	}
	return nil, fmt.Errorf("%s-blocket avslutas aldrig", open)
}
