package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"

	"golang.org/x/term"
)

// pinEnvVar är miljövariabeln som kan innehålla PIN-koden vid automatisering.
const pinEnvVar = "DOCCTL_PIN"

// pinSource beskriver var PIN-koden till seal kan komma ifrån.
type pinSource struct {
	flag    string // värdet av --pin (osäkert, syns i processlistan)
	flagSet bool
	file    string // --pin-file
	env     string // värdet av DOCCTL_PIN
	// prompt frågar efter PIN-koden interaktivt. nil om stdin inte är en terminal.
	prompt func() ([]byte, error)
	warn   io.Writer
}

// resolvePIN väljer PIN-kod i ordningen --pin-file, --pin, DOCCTL_PIN och
// till sist en interaktiv fråga.
func resolvePIN(src pinSource) ([]byte, error) {
	if src.flagSet && src.file != "" {
		return nil, errors.New("ange antingen --pin eller --pin-file, inte båda")
	}
	switch {
	case src.file != "":
		return readPINFile(src.file, src.warn)
	case src.flagSet:
		fmt.Fprintln(src.warn, "⚠️  --pin är osäkert: PIN-koden hamnar i skalhistoriken och syns i processlistan. Använd hellre --pin-file, "+pinEnvVar+" eller ange den interaktivt.")
		return []byte(src.flag), nil
	case src.env != "":
		return []byte(src.env), nil
	case src.prompt != nil:
		return src.prompt()
	default:
		return nil, errors.New("ingen PIN-kod angiven: kör kommandot i en terminal för att ange den interaktivt, eller använd --pin-file eller " + pinEnvVar)
	}
}

// readPINFile läser PIN-koden från path. En avslutande radbrytning tas bort.
func readPINFile(path string, warn io.Writer) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("kunde inte läsa PIN-filen: %w", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		fmt.Fprintf(warn, "⚠️  PIN-filen %s kan läsas av andra användare. Kör: chmod 600 %s\n", path, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("kunde inte läsa PIN-filen: %w", err)
	}
	pin := strings.TrimSuffix(string(data), "\n")
	pin = strings.TrimSuffix(pin, "\r")
	return []byte(pin), nil
}

// terminalPrompt returnerar en funktion som läser PIN-koden från terminalen
// utan eko, eller nil om stdin inte är en terminal.
func terminalPrompt() func() ([]byte, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return nil
	}
	return func() ([]byte, error) {
		fmt.Fprint(os.Stderr, "PIN-kod: ")
		pin, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return nil, fmt.Errorf("kunde inte läsa PIN-koden: %w", err)
		}
		return pin, nil
	}
}
