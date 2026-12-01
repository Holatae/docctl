package app

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const maxNameLength = 100

var orgIDPattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)

// ValidateOrgID kontrollerar att ett org-ID (kortnamn) bara innehåller
// bokstäverna A–Z, siffror och bindestreck. ID:t används i mappnamn och i
// nyckelfilernas namn ({orgID}_{fingeravtryck}.asc).
func ValidateOrgID(id string) error {
	if id == "" {
		return fmt.Errorf("kortnamnet får inte vara tomt")
	}
	if len(id) > 32 {
		return fmt.Errorf("kortnamnet får vara högst 32 tecken")
	}
	if !orgIDPattern.MatchString(id) {
		return fmt.Errorf("kortnamnet %q får bara innehålla A–Z, a–z, 0–9 och bindestreck", id)
	}
	return nil
}

// ValidateDate kontrollerar att date är ett giltigt datum på formen ÅÅÅÅ-MM-DD.
func ValidateDate(date string) error {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return fmt.Errorf("ogiltigt datum %q, använd formen ÅÅÅÅ-MM-DD (t.ex. 2025-05-05)", date)
	}
	return nil
}

// ValidateName kontrollerar att ett namn (organ, kategori, dokumentnamn) går
// att använda som ett enda mappnamn på alla plattformar. what beskriver
// fältet i felmeddelandet, t.ex. "organets namn".
func ValidateName(name, what string) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("%s får inte vara tomt", what)
	}
	if !utf8.ValidString(name) {
		return fmt.Errorf("%s innehåller ogiltiga tecken", what)
	}
	if utf8.RuneCountInString(name) > maxNameLength {
		return fmt.Errorf("%s får vara högst %d tecken", what, maxNameLength)
	}
	if strings.Contains(name, "..") {
		return fmt.Errorf("%s får inte innehålla \"..\"", what)
	}
	if name != strings.TrimSpace(name) {
		return fmt.Errorf("%s får inte börja eller sluta med mellanslag", what)
	}
	if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") {
		return fmt.Errorf("%s får inte börja eller sluta med punkt", what)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s får inte innehålla radbrytningar eller andra styrtecken", what)
		}
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return fmt.Errorf("%s får inte innehålla tecknet %q", what, r)
		}
	}
	return nil
}

// validateText kontrollerar fritext som inte används i sökvägar men som
// skrivs till konfiguration och mallar, t.ex. föreningens fullständiga namn.
func validateText(text, what string) error {
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("%s får inte vara tomt", what)
	}
	for _, r := range text {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s får inte innehålla radbrytningar eller andra styrtecken", what)
		}
	}
	return nil
}
