package keys_test

import (
	"strings"
	"testing"

	"github.com/Holatae/docctl/internal/keys"
)

func TestFormatFingerprint(t *testing.T) {
	cases := map[string]string{
		"B45B67818018218AC5A689EAA15BE32DEB2C51A0": "B45B 6781 8018 218A C5A6 89EA A15B E32D EB2C 51A0",
		"ABCDEF":   "ABCD EF",
		"":         "",
		"ABCD1234": "ABCD 1234",
	}
	for in, want := range cases {
		if got := keys.FormatFingerprint(in); got != want {
			t.Errorf("FormatFingerprint(%q) = %q, vill ha %q", in, got, want)
		}
	}
}

func TestKeyMeta_FullFingerprint(t *testing.T) {
	dir := t.TempDir()
	shortFP, err := keys.GenerateKey(dir, "org", "Namn", "Roll", "n@test.com", []byte("korrekt häst batteri"), nil)
	if err != nil {
		t.Fatal(err)
	}
	metas, err := keys.ListKeysForOrg(dir, "org")
	if err != nil || len(metas) != 1 {
		t.Fatalf("ListKeysForOrg: %v (antal %d)", err, len(metas))
	}
	fp := metas[0].Fingerprint
	if len(fp) != 40 {
		t.Fatalf("Fingerprint ska ha 40 hex-tecken, fick %d: %q", len(fp), fp)
	}
	if !strings.HasSuffix(fp, shortFP) || metas[0].ShortFP != shortFP {
		t.Errorf("ShortFP %q ska vara slutet av Fingerprint %q", shortFP, fp)
	}
	if strings.ToUpper(fp) != fp {
		t.Errorf("Fingerprint ska vara versaler: %q", fp)
	}
}
