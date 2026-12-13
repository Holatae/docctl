package keys_test

import (
	"testing"

	"github.com/Holatae/docctl/internal/keys"
)

func TestValidatePassphrase(t *testing.T) {
	for _, bad := range []string{"", "123456", "kort fras", "åäöåäöåäöåä"} {
		if err := keys.ValidatePassphrase(bad); err == nil {
			t.Errorf("ValidatePassphrase(%q) borde avvisas", bad)
		}
	}
	for _, ok := range []string{"korrekt häst batteri", "åäöåäöåäöåäö", "123456789012"} {
		if err := keys.ValidatePassphrase(ok); err != nil {
			t.Errorf("ValidatePassphrase(%q) borde godkännas: %v", ok, err)
		}
	}
}
