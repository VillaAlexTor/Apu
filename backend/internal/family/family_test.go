package family

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeName(t *testing.T) {
	for _, invalid := range []string{"", "  \u00a0", "\nA", "A\x00B", "\xFF", strings.Repeat("ñ", 161)} {
		if _, err := NormalizeName(invalid); !errors.Is(err, ErrInvalidName) {
			t.Errorf("expected invalid family name for %q, got %v", invalid, err)
		}
	}
	for _, name := range []string{"Ángel Ñandú", strings.Repeat("ñ", 160)} {
		got, err := NormalizeName(name)
		if err != nil || got != name {
			t.Errorf("unexpected name %q, error %v", got, err)
		}
	}
	if name, err := NormalizeName("  Familia A  "); err != nil || name != "Familia A" {
		t.Errorf("name was not trimmed: %q, error %v", name, err)
	}
}
