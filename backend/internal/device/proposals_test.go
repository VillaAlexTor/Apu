package device

import "testing"

func TestTimingCodesAcrossClients(t *testing.T) {
	for _, code := range []string{"UYR-JK8-Y8U", "5B7-JEA-GTA", "5CA-88F-AP7", "5B9-BY9-K7B"} {
		if !validTimingCode(code) {
			t.Errorf("rejected %s", code)
		}
	}
	for _, code := range []string{"", "UYR-JK8-Y8A", "uyr-jk8-y8u", "UYRJK8Y8U", "UYR-JK8-Y8U ", "AAA-AAA-AAA", "com.example", "U0R-JK8-Y8U"} {
		if validTimingCode(code) {
			t.Errorf("unexpectedly accepted %q", code)
		}
	}
}
