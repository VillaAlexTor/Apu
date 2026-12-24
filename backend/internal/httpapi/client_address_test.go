package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestOnlyTrustedPeersMayProvideClientAddress(t *testing.T) {
	const proxy = "192.0.2.5:3128"
	const direct = "198.51.100.3:1400"
	s := &Server{config: Config{TrustedProxies: []netip.Prefix{
		netip.MustParsePrefix("192.0.2.5/32"), netip.MustParsePrefix("2001:db8::/64"),
	}}}
	for _, tc := range []struct {
		peer   string
		header []string
		want   string
	}{
		{direct, []string{"192.0.2.123"}, "198.51.100.3"},
		{proxy, nil, "192.0.2.5"},
		{proxy, []string{"198.51.100.10"}, "198.51.100.10"},
		{proxy, []string{"::ffff:198.51.100.10"}, "198.51.100.10"},
		{"[2001:db8::1]:1030", []string{"2001:0db8:1::04"}, "2001:db8:1::4"},
		{"[::ffff:192.0.2.5]:1030", []string{"198.51.100.10"}, "198.51.100.10"},
		{proxy, []string{"198.51.100.10", "198.51.100.11"}, ""},
		{proxy, []string{"198.51.100.10, 198.51.100.11"}, ""},
		{proxy, []string{"::"}, ""},
		{proxy, []string{"fe80::1%eth0"}, ""},
		{proxy, []string{"unknown"}, ""},
		{proxy, []string{"198.51.100.10:1234"}, ""},
	} {
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r.RemoteAddr = tc.peer
		r.Header.Set("X-Real-IP", "192.0.2.99")
		for _, value := range tc.header {
			r.Header.Add("X-Forwarded-For", value)
		}
		w := httptest.NewRecorder()
		s.proxyAddress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := clientIP(r); got != tc.want || r.RemoteAddr != tc.peer {
				t.Fatalf("peer %q: got %q, want %q", tc.peer, got, tc.want)
			}
			w.WriteHeader(204)
		})).ServeHTTP(w, r)
		if (tc.want == "" && w.Code != 400) || (tc.want != "" && w.Code != 204) {
			t.Fatalf("trusted origin check returned %d", w.Code)
		}
	}
}
