package device

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestManualPairingCode(t *testing.T) {
	code := newCode()
	groups := strings.Split(code, "-")
	if len(groups) != 4 {
		t.Fatalf("expected four groups")
	}
	for _, group := range groups {
		if len(group) != 4 {
			t.Fatal("wrong group size")
		}
	}
	prefix, complete, err := hashes(code)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{strings.ToLower(code), strings.Join(groups, " "), strings.Join(groups, ""), "  " + code + "  "} {
		a, b, err := hashes(text)
		if err != nil || !bytes.Equal(prefix, a) || !bytes.Equal(complete, b) {
			t.Fatal("display format changed the lookup")
		}
	}
	for _, invalid := range []string{"", "ABCD-EFGH-JKLM-NPQ", "ABCD-EFGH-JKLM-NPQRX", "ABCD-EFGH-JKLM-NPQO", "ABCD-EFGH-JKLM-NPQ0", "ABCD-EFGH-JKLM-NPQ1", "ABCD-EFGH-JKLM-NPQI", "ABCDEF\r\nGHJKLMNP"} {
		a, b, err := hashes(invalid)
		if a != nil || b != nil || !errors.Is(err, ErrCode) {
			t.Fatal("invalid input produced a lookup")
		}
	}
}

func TestConfirmationRejectsMisleadingOrInvalidMetadata(t *testing.T) {
	valid := Confirmation{Accepted: true, ConsentVersion: ConsentVersion, PairingID: "4db0f00b-bfc5-4932-bff2-c062e3a262ab", Alias: "Teléfono de prueba", AppVersion: "0.1.0"}
	if !valid.valid() {
		t.Fatal("valid data refused")
	}
	for _, alias := range []string{"", "  ", " a", "a ", "uno\ndos", "A\u202EB", "A\u200BB", strings.Repeat("á", 81)} {
		c := valid
		c.Alias = alias
		if c.valid() {
			t.Errorf("unexpected alias %q", alias)
		}
	}
	c := valid
	c.Alias = strings.Repeat("á", 80)
	if !c.valid() {
		t.Fatal("limit must count Unicode characters")
	}
	for _, version := range []string{"", "-1", "v1\n", strings.Repeat("2", 41)} {
		c := valid
		c.AppVersion = version
		if c.valid() {
			t.Errorf("unexpected app version %q", version)
		}
	}
}
