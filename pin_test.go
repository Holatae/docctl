package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestResolvePIN_Precedence(t *testing.T) {
	dir := t.TempDir()
	pinFile := filepath.Join(dir, "pin")
	if err := os.WriteFile(pinFile, []byte("från-fil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	prompt := func() ([]byte, error) { return []byte("från-prompt"), nil }

	cases := []struct {
		name string
		src  pinSource
		want string
	}{
		{"fil", pinSource{file: pinFile, env: "från-env", prompt: prompt}, "från-fil"},
		{"flagga", pinSource{flag: "från-flagga", flagSet: true, env: "från-env", prompt: prompt}, "från-flagga"},
		{"env", pinSource{env: "från-env", prompt: prompt}, "från-env"},
		{"prompt", pinSource{prompt: prompt}, "från-prompt"},
		{"tom flagga räknas", pinSource{flagSet: true, prompt: prompt}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var warn bytes.Buffer
			c.src.warn = &warn
			got, err := resolvePIN(c.src)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Errorf("fick %q, vill ha %q", got, c.want)
			}
		})
	}
}

func TestResolvePIN_FlagWarns(t *testing.T) {
	var warn bytes.Buffer
	if _, err := resolvePIN(pinSource{flag: "123456", flagSet: true, warn: &warn}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warn.String(), "osäkert") {
		t.Errorf("--pin borde ge en varning, fick %q", warn.String())
	}
}

func TestResolvePIN_Errors(t *testing.T) {
	var warn bytes.Buffer
	if _, err := resolvePIN(pinSource{warn: &warn}); err == nil {
		t.Error("utan PIN och utan terminal borde det bli fel")
	}
	if _, err := resolvePIN(pinSource{flagSet: true, file: "x", warn: &warn}); err == nil {
		t.Error("--pin och --pin-file samtidigt borde ge fel")
	}
	if _, err := resolvePIN(pinSource{file: filepath.Join(t.TempDir(), "saknas"), warn: &warn}); err == nil {
		t.Error("en PIN-fil som saknas borde ge fel")
	}
	promptErr := errors.New("avbruten")
	if _, err := resolvePIN(pinSource{prompt: func() ([]byte, error) { return nil, promptErr }, warn: &warn}); !errors.Is(err, promptErr) {
		t.Errorf("fel från prompten ska returneras, fick %v", err)
	}
}

func TestReadPINFile(t *testing.T) {
	dir := t.TempDir()
	for content, want := range map[string]string{
		"123456\n":   "123456",
		"123456\r\n": "123456",
		"123456":     "123456",
		" 12 34 \n":  " 12 34 ",
	} {
		p := filepath.Join(dir, "pin")
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		var warn bytes.Buffer
		got, err := readPINFile(p, &warn)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("readPINFile(%q) = %q, vill ha %q", content, got, want)
		}
		if warn.Len() != 0 {
			t.Errorf("oväntad varning för fil med 0600: %q", warn.String())
		}
	}
}

func TestReadPINFile_WarnsOnOpenPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("filrättigheter kontrolleras inte på Windows")
	}
	p := filepath.Join(t.TempDir(), "pin")
	if err := os.WriteFile(p, []byte("123456"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o644); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer
	if _, err := readPINFile(p, &warn); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warn.String(), "chmod 600") {
		t.Errorf("förväntade varning om rättigheter, fick %q", warn.String())
	}
}
