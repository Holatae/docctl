package seal

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTestZIP skriver en ZIP-fil med files (namn → innehåll), komprimerade
// med deflate.
func writeTestZIP(t *testing.T, files map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestVerifyZIPLimits(t *testing.T) {
	many := map[string][]byte{}
	for i := range 11 {
		many[strings.Repeat("a", i+1)+".txt"] = []byte("x")
	}
	bomb := map[string][]byte{"nollor.bin": bytes.Repeat([]byte{0}, 4<<20)}
	big := map[string][]byte{"a.bin": bytes.Repeat([]byte("abcdefgh"), 1<<10)}

	for _, tc := range []struct {
		name   string
		files  map[string][]byte
		limits ZIPLimits
	}{
		{"antal poster", many, ZIPLimits{MaxEntries: 10}},
		{"komprimeringsgrad", bomb, ZIPLimits{}},
		{"total storlek", big, ZIPLimits{MaxTotalSize: 1 << 10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := VerifyZIP(writeTestZIP(t, tc.files), VerifyOptions{ZIPLimits: tc.limits})
			if !errors.Is(err, ErrZIPLimit) {
				t.Fatalf("förväntade ErrZIPLimit, fick %v", err)
			}
		})
	}

	// Med högre gränser kommer verifieringen förbi kontrollen (och
	// misslyckas sedan för att arkivet inte är förseglat).
	_, err := VerifyZIP(writeTestZIP(t, bomb), VerifyOptions{ZIPLimits: ZIPLimits{MaxRatio: 1 << 20}})
	if err == nil || errors.Is(err, ErrZIPLimit) {
		t.Fatalf("förväntade fel om saknat manifest, fick %v", err)
	}
}

func TestZIPLimitsDefaults(t *testing.T) {
	if got := (ZIPLimits{}).withDefaults(); got != DefaultZIPLimits {
		t.Errorf("withDefaults() = %+v", got)
	}
	custom := ZIPLimits{MaxEntries: 5}.withDefaults()
	if custom.MaxEntries != 5 || custom.MaxTotalSize != DefaultZIPLimits.MaxTotalSize {
		t.Errorf("withDefaults() = %+v", custom)
	}
}
