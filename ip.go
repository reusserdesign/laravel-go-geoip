package geoip

import (
	"net/netip"
	"strings"

	"go.laravel.com/web"
)

// fallbackIP is what torann/geoip's getClientIP returns when no address is
// public.
const fallbackIP = "127.0.0.0"

// reservedV4 are the IPv4 networks PHP's FILTER_FLAG_NO_PRIV_RANGE and
// FILTER_FLAG_NO_RES_RANGE refuse, which torann/geoip doesn't look up.
var reservedV4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

// Public reports whether ip is an address a service can locate: a valid IPv4
// address outside the private and reserved ranges, or a valid IPv6 address
// that isn't unique local (fc00::/7), loopback, unspecified or link-local.
// Lookups of any other address return the default location.
func Public(ip string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil || addr.Zone() != "" {
		return false
	}
	addr = addr.Unmap()
	if addr.Is4() {
		for _, network := range reservedV4 {
			if network.Contains(addr) {
				return false
			}
		}

		return true
	}

	return !addr.IsPrivate() && !addr.IsLoopback() && !addr.IsUnspecified() &&
		!addr.IsLinkLocalUnicast()
}

// clientHeaders are the headers torann/geoip's getClientIP reads, in its
// order. An empty name stands for the connection's address, REMOTE_ADDR.
var clientHeaders = []string{
	"X-Forwarded-For",
	"Client-IP",
	"X-Real-IP",
	"X-Forwarded",
	"Forwarded-For",
	"Forwarded",
	"",
	"X-Forwarded-IP",
	"X-Cluster-Client-IP",
}

// ClientIP returns the public address r came from, or 127.0.0.0 when it has
// none, such as in local development.
//
// By default it's r.IP(), which believes X-Forwarded-For only from the
// proxies the application trusts. With GEOIP_TRUST_HEADERS on, it reads the
// headers torann/geoip reads, in its order (X-Forwarded-For, Client-IP,
// X-Real-IP, X-Forwarded, Forwarded-For, Forwarded, the connection's
// address, X-Forwarded-IP, X-Cluster-Client-IP), and returns the first
// public address in them. Any client can send those headers, so turn it on
// only behind a proxy that replaces them.
func (g *GeoIP) ClientIP(r *web.Request) string {
	if r == nil {
		return fallbackIP
	}
	if !g.config.TrustHeaders {
		if ip := r.IP(); Public(ip) {
			return strings.TrimSpace(ip)
		}

		return fallbackIP
	}
	for _, name := range clientHeaders {
		var values []string
		if name == "" {
			values = []string{r.IP()}
		} else {
			values = r.Header.Values(name)
		}
		for _, value := range values {
			for candidate := range strings.SplitSeq(value, ",") {
				if ip := headerAddress(candidate); Public(ip) {
					return ip
				}
			}
		}
	}

	return fallbackIP
}

// headerAddress returns the address in one element of a forwarding header:
// a bare address, a Forwarded for= pair, or either with a port or brackets.
func headerAddress(value string) string {
	value = strings.TrimSpace(value)
	for pair := range strings.SplitSeq(value, ";") {
		if key, rest, ok := strings.Cut(strings.TrimSpace(pair), "="); ok && strings.EqualFold(key, "for") {
			value = rest
			break
		}
	}
	value = strings.Trim(value, `"`)
	if addr, err := netip.ParseAddrPort(value); err == nil {
		return addr.Addr().String()
	}

	return strings.Trim(value, "[]")
}
