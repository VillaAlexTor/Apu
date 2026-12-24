package httpapi

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

type clientAddressKey struct{}

// The immediate peer remains available as RemoteAddr. Only the admission
// counters consume the client address asserted by a configured proxy.
func (s *Server) proxyAddress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(s.config.TrustedProxies) != 0 && len(r.Header.Values("X-Forwarded-For")) != 0 {
			peer, err := netip.ParseAddrPort(r.RemoteAddr)
			if err == nil && peer.Addr().Zone() == "" {
				for _, prefix := range s.config.TrustedProxies {
					if !prefix.Contains(peer.Addr().Unmap()) {
						continue
					}
					// The last proxy must replace incoming headers with one IP.
					// Never choose an arbitrary element of an unverified chain.
					addr, err := netip.ParseAddr(strings.TrimSpace(singleHeader(r, "X-Forwarded-For")))
					if err != nil || addr.Zone() != "" || addr.Unmap().IsUnspecified() || addr.Unmap().IsMulticast() {
						writeError(w, http.StatusBadRequest, "invalid_client_address", "La dirección de origen no es válida.")
						return
					}
					r = r.WithContext(context.WithValue(r.Context(), clientAddressKey{}, addr.Unmap().String()))
					break
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	if addr, ok := r.Context().Value(clientAddressKey{}).(string); ok {
		return addr
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Unmap().String()
	}
	// Non-IP transports share a fixed budget.
	return "unknown"
}
