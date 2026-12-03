package seal

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestManifestRoundTrip(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	when := time.Date(2026, 12, 1, 14, 3, 0, 0, loc)
	entries := []FileEntry{
		{PublicKeyName, strings.Repeat("a", 64)},
		{"bilagor/budget 2025.pdf", strings.Repeat("b", 64)},
		{"årsmöte `utkast`.pdf", strings.Repeat("c", 64)},
	}
	data, err := buildManifest(entries, when, "docctl v1.0.0", "B45B67818018218AC5A689EAA15BE32DEB2C51A0",
		[]MetadataField{
			{"organization", "Miljö\nföreningen"},
			{"organization-number", "802000-1234"},
			{"tomt", ""},
		}, SwedishTexts)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "sealed-at: 2026-12-01T14:03:00+01:00\n") {
		t.Errorf("Förseglingstiden saknar ISO 8601 med tidszon:\n%s", data)
	}

	m, err := ParseManifest(data)
	if err != nil {
		t.Fatalf("ParseManifest: %v\n%s", err, data)
	}
	if m.FormatVersion != FormatVersion {
		t.Errorf("FormatVersion = %d", m.FormatVersion)
	}
	if !m.SealedAt.Equal(when) {
		t.Errorf("SealedAt = %v, förväntade %v", m.SealedAt, when)
	}
	if _, offset := m.SealedAt.Zone(); offset != 3600 {
		t.Errorf("Tidszonen försvann: %v", m.SealedAt)
	}
	if m.Generator != "docctl v1.0.0" || m.SignerFingerprint != "B45B67818018218AC5A689EAA15BE32DEB2C51A0" {
		t.Errorf("Generator/SignerFingerprint = %q/%q", m.Generator, m.SignerFingerprint)
	}
	if got := m.Metadata["organization"]; got != "Miljö föreningen" {
		t.Errorf("organization = %q, radbrytningen borde ersättas med mellanslag", got)
	}
	if _, ok := m.Metadata["tomt"]; ok {
		t.Error("Fält med tomt värde borde utelämnas")
	}
	if !slices.Equal(m.Files, entries) {
		t.Errorf("Files = %v, förväntade %v", m.Files, entries)
	}
}

func TestManifestTextsDoNotAffectParsing(t *testing.T) {
	entries := []FileEntry{{"a.pdf", strings.Repeat("a", 64)}}
	for _, texts := range []Texts{SwedishTexts, EnglishTexts, {Title: "```sha256sums", Contents: "x\n```"}} {
		data, err := buildManifest(entries, time.Now(), "", "FP", nil, texts)
		if err != nil {
			t.Fatal(err)
		}
		m, err := ParseManifest(data)
		if err != nil {
			t.Fatalf("ParseManifest med texterna %+v: %v\n%s", texts, err, data)
		}
		if !slices.Equal(m.Files, entries) {
			t.Errorf("Files = %v", m.Files)
		}
	}
}

func TestBuildManifestRejectsBadMetadata(t *testing.T) {
	for _, f := range []MetadataField{
		{KeySealedAt, "2020-01-01T00:00:00Z"},
		{KeySignerFingerprint, "falskt"},
		{"Versaler", "x"},
		{"med mellanslag", "x"},
		{"kolon:", "x"},
	} {
		if _, err := buildManifest(nil, time.Now(), "", "FP", []MetadataField{f}, SwedishTexts); err == nil {
			t.Errorf("buildManifest accepterade metadatafältet %q", f.Key)
		}
	}
}

func TestParseManifestRejects(t *testing.T) {
	valid, err := buildManifest([]FileEntry{
		{"a.pdf", strings.Repeat("a", 64)},
		{"b.pdf", strings.Repeat("b", 64)},
	}, time.Now(), "", "FP", nil, SwedishTexts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseManifest(valid); err != nil {
		t.Fatalf("giltigt manifest underkändes: %v", err)
	}
	v := string(valid)
	a := strings.Repeat("a", 64)
	b := strings.Repeat("b", 64)
	cases := map[string]string{
		"CRLF":              strings.ReplaceAll(v, "\n", "\r\n"),
		"saknat metadata":   strings.Replace(v, metadataFence, "```", 1),
		"saknade hashar":    strings.Replace(v, sumsFence, "```", 1),
		"okänd version":     strings.Replace(v, "format-version: 1", "format-version: 2", 1),
		"fel format":        strings.Replace(v, "format: docctl-manifest", "format: annat", 1),
		"ogiltig tid":       strings.Replace(v, "sealed-at: ", "sealed-at: igår ", 1),
		"dubblett":          strings.Replace(v, b+"  b.pdf", a+"  a.pdf", 1),
		"osorterad":         strings.Replace(v, "a.pdf", "c.pdf", 1),
		"en mellanslag":     strings.Replace(v, a+"  a.pdf", a+" a.pdf", 1),
		"versaler i hash":   strings.Replace(v, a, strings.ToUpper(a), 1),
		"punkt-punkt":       strings.Replace(v, "a.pdf", "../a.pdf", 1),
		"absolut sökväg":    strings.Replace(v, "a.pdf", "/a.pdf", 1),
		"omvänt snedstreck": strings.Replace(v, "a.pdf", `bilagor\a.pdf`, 1),
		"ej avslutat block": strings.TrimSuffix(v, "```\n"),
		"två hashblock":     v + sumsFence + "\n```\n",
		"dubbel metadata":   strings.Replace(v, "format-version: 1\n", "format-version: 1\nformat-version: 1\n", 1),
	}
	for name, data := range cases {
		if _, err := ParseManifest([]byte(data)); err == nil {
			t.Errorf("%s: ParseManifest accepterade ett ogiltigt manifest:\n%s", name, data)
		}
	}
}

func TestValidatePath(t *testing.T) {
	for _, ok := range []string{"a.pdf", "bilagor/budget 2025.pdf", "årsmöte `utkast`.pdf", ".dold"} {
		if err := ValidatePath(ok); err != nil {
			t.Errorf("ValidatePath(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "/a", "a/", "a//b", "./a", "a/../b", "..",
		"rad\nbrytning", "vagn\rretur", `bak\snedstreck`,
		"ä.pdf", // NFD: a + kombinerande trema
		"\xff.pdf",
	} {
		if err := ValidatePath(bad); err == nil {
			t.Errorf("ValidatePath(%q) godkände en ogiltig sökväg", bad)
		}
	}
}

func TestSealRejectsUnrepresentableFileNames(t *testing.T) {
	for _, name := range []string{"rad\nbrytning.pdf", `bak\snedstreck.pdf`} {
		dir := makeDir(t, map[string]string{"a.pdf": "a"})
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Skipf("filsystemet tillåter inte %q: %v", name, err)
		}
		if _, err := Seal(dir, testSigner(t), Options{}); err == nil {
			t.Errorf("Seal accepterade filnamnet %q", name)
		}
	}
}

// TestSealNormalizesToNFC kontrollerar att ett filnamn i NFD (som macOS kan
// ge) skrivs i NFC i manifestet och i ZIP-arkivet.
func TestSealNormalizesToNFC(t *testing.T) {
	nfd := "ärsmöte.pdf"
	nfc := "ärsmöte.pdf"
	dir := makeDir(t, map[string]string{nfd: "x"})
	zipPath := filepath.Join(filepath.Dir(dir), "paket.zip")
	if _, err := Seal(dir, testSigner(t), Options{ZIPPath: zipPath}); err != nil {
		t.Fatal(err)
	}
	if got := manifestPaths(t, dir); !slices.Contains(got, nfc) {
		t.Errorf("Manifestet innehåller %q, förväntade NFC-namnet %q", got, nfc)
	}
	if got := zipNames(t, zipPath); !slices.Contains(got, nfc) {
		t.Errorf("ZIP innehåller %q, förväntade NFC-namnet %q", got, nfc)
	}
}

func TestSealRejectsNormalizationCollision(t *testing.T) {
	dir := makeDir(t, map[string]string{"ärsmöte.pdf": "nfc"})
	if err := os.WriteFile(filepath.Join(dir, "ärsmöte.pdf"), []byte("nfd"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 {
		t.Skip("filsystemet normaliserar filnamn")
	}
	if _, err := Seal(dir, testSigner(t), Options{}); err == nil {
		t.Fatal("Seal accepterade två filer med samma namn efter normalisering")
	}
}

func TestSealWritesMetadata(t *testing.T) {
	dir := makeDir(t, map[string]string{"a.pdf": "a"})
	signer := testSigner(t)
	res, err := Seal(dir, signer, Options{
		Generator: "testverktyg 1.0",
		Metadata:  []MetadataField{{"organization", "Testföreningen"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseManifest([]byte(readManifest(t, dir)))
	if err != nil {
		t.Fatal(err)
	}
	if m.SignerFingerprint != signer.Fingerprint() {
		t.Errorf("signer-fingerprint = %q, förväntade %q", m.SignerFingerprint, signer.Fingerprint())
	}
	if m.Generator != "testverktyg 1.0" || m.Metadata["organization"] != "Testföreningen" {
		t.Errorf("Metadata = %v", m.Metadata)
	}
	if !m.SealedAt.Equal(res.SealedAt) {
		t.Errorf("sealed-at = %v, Result.SealedAt = %v", m.SealedAt, res.SealedAt)
	}
}

func TestMultiManifestRoundTrip(t *testing.T) {
	at := time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)
	signers := []SignerEntry{
		{strings.Repeat("A", 40), "Mötesordförande", "Anna Andersson"},
		{strings.Repeat("B", 64), "Justerare", "Bertil Berg"},
	}
	data, err := buildMultiManifest([]FileEntry{{"a.pdf", strings.Repeat("a", 64)}}, at, "docctl test", signers, nil, SwedishTexts)
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseManifest(data)
	if err != nil {
		t.Fatalf("ParseManifest: %v\n%s", err, data)
	}
	if m.FormatVersion != FormatVersionMultiSigner || !m.PreparedAt.Equal(at) || m.Generator != "docctl test" {
		t.Errorf("fel metadata: %+v", m)
	}
	if !slices.Equal(m.Signers, signers) {
		t.Errorf("Signers = %+v", m.Signers)
	}
	if !strings.Contains(string(data), "## Signerare\n\n```docctl-signers\n"+strings.Repeat("A", 40)+"  Mötesordförande  Anna Andersson\n") {
		t.Errorf("oväntat signerarblock:\n%s", data)
	}
}

func TestParseMultiManifestRejects(t *testing.T) {
	fpA := strings.Repeat("A", 40)
	fpB := strings.Repeat("B", 40)
	valid, err := buildMultiManifest([]FileEntry{{"a.pdf", strings.Repeat("a", 64)}}, time.Now(), "",
		[]SignerEntry{{fpA, "Ordförande", "Anna"}, {fpB, "Justerare", "Bertil"}}, nil, SwedishTexts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ParseManifest(valid); err != nil {
		t.Fatalf("giltigt manifest underkändes: %v", err)
	}
	v := string(valid)
	cases := map[string]string{
		"saknat signerarblock":    strings.Replace(v, signersFence, "```", 1),
		"tomt signerarblock":      strings.Replace(v, fpA+"  Ordförande  Anna\n"+fpB+"  Justerare  Bertil\n", "", 1),
		"signer-fingerprint":      strings.Replace(v, "format-version: 2\n", "format-version: 2\nsigner-fingerprint: "+fpA+"\n", 1),
		"saknad prepared-at":      strings.Replace(v, "prepared-at: ", "prepared: ", 1),
		"dubblett":                strings.Replace(v, fpB+"  Justerare", fpA+"  Justerare", 1),
		"kort fingeravtryck":      strings.Replace(v, fpA, "AAAAAAAA", 1),
		"gemener i fingeravtryck": strings.Replace(v, fpA, strings.ToLower(fpA), 1),
		"saknat namn":             strings.Replace(v, "  Ordförande  Anna", "  Ordförande", 1),
		"tom roll":                strings.Replace(v, "  Ordförande  Anna", "    Anna", 1),
		"dubbla mellanslag":       strings.Replace(v, "  Anna", "  Anna  Andersson", 1),
		"två signerarblock":       v + signersFence + "\n```\n",
		"signerare i version 1":   strings.Replace(strings.Replace(v, "format-version: 2", "format-version: 1", 1), "prepared-at", "sealed-at", 1),
	}
	for name, data := range cases {
		if _, err := ParseManifest([]byte(data)); err == nil {
			t.Errorf("%s: ParseManifest accepterade ett ogiltigt manifest:\n%s", name, data)
		}
	}
}
