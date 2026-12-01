package keys_test

import (
	"testing"

	"github.com/Holatae/docctl/internal/keys"
)

func TestValidatePIN(t *testing.T) {
	for _, bad := range []string{"", "1", "12345", "åäö"} {
		if err := keys.ValidatePIN(bad); err == nil {
			t.Errorf("ValidatePIN(%q) borde avvisas", bad)
		}
	}
	for _, ok := range []string{"123456", "lång lösenfras", "åäöåäö"} {
		if err := keys.ValidatePIN(ok); err != nil {
			t.Errorf("ValidatePIN(%q) borde godkännas: %v", ok, err)
		}
	}
}
