package geoip

import (
	"maps"
	"strings"
)

// Location is where an IP address is, as a service found it, or the default
// location when no service could. Its JSON names are torann/geoip's attribute
// names, which is also how it's cached.
type Location struct {
	// IP is the address that was looked up.
	IP string `json:"ip"`
	// ISOCode is the country's ISO 3166-1 alpha-2 code, such as US.
	ISOCode string `json:"iso_code"`
	// Country is the country's name.
	Country string `json:"country"`
	// City is the city's name.
	City string `json:"city"`
	// State is the most specific subdivision's code, such as CT.
	State string `json:"state"`
	// StateName is the most specific subdivision's name, such as Connecticut.
	StateName string `json:"state_name"`
	// PostalCode is the postal or ZIP code.
	PostalCode string `json:"postal_code"`
	// Lat is the latitude.
	Lat float64 `json:"lat"`
	// Lon is the longitude.
	Lon float64 `json:"lon"`
	// Timezone is the IANA time zone, such as America/New_York.
	Timezone string `json:"timezone"`
	// Continent is the continent's two-letter code, such as NA.
	Continent string `json:"continent"`
	// Currency is the country's ISO 4217 currency code, such as USD, from
	// the service or else from the country's code when
	// GEOIP_INCLUDE_CURRENCY is on.
	Currency string `json:"currency"`
	// Default reports whether this is the default location, returned when
	// the address is private or reserved or the service failed.
	Default bool `json:"default"`
	// Cached reports whether the location was read from the cache.
	Cached bool `json:"cached"`
	// Localizations are the country, state and city names in each of the
	// MaxMind services' locales, keyed by locale.
	Localizations map[string]Localization `json:"localizations,omitempty"`
	// Extra holds the rest of a service's answer, for the services whose
	// whole answer torann/geoip kept (ipgeolocation and ipfinder).
	Extra map[string]any `json:"extra,omitempty"`
}

// Localization is a location's names in one locale.
type Localization struct {
	Country   string `json:"country"`
	StateName string `json:"state_name"`
	City      string `json:"city"`
}

// DisplayName returns "City, State", or only the state when there is no
// city, as torann/geoip's display_name attribute does.
func (l *Location) DisplayName() string {
	return strings.TrimPrefix(l.City+", "+l.State, ", ")
}

// Same reports whether the location is for ip.
func (l *Location) Same(ip string) bool {
	return l.IP == ip
}

// Clone returns a copy of l that shares nothing with it.
func (l *Location) Clone() *Location {
	c := *l
	c.Localizations = maps.Clone(l.Localizations)
	c.Extra = maps.Clone(l.Extra)

	return &c
}

// ToMap returns the location as torann/geoip's toArray does: its attributes
// by name.
func (l *Location) ToMap() map[string]any {
	m := map[string]any{
		"ip":          l.IP,
		"iso_code":    l.ISOCode,
		"country":     l.Country,
		"city":        l.City,
		"state":       l.State,
		"state_name":  l.StateName,
		"postal_code": l.PostalCode,
		"lat":         l.Lat,
		"lon":         l.Lon,
		"timezone":    l.Timezone,
		"continent":   l.Continent,
		"currency":    l.Currency,
		"default":     l.Default,
		"cached":      l.Cached,
	}
	if l.Localizations != nil {
		m["localizations"] = maps.Clone(l.Localizations)
	}
	for key, value := range l.Extra {
		if _, taken := m[key]; !taken {
			m[key] = value
		}
	}

	return m
}

// DefaultLocation is torann/geoip's default location: New Haven,
// Connecticut.
func DefaultLocation() Location {
	return Location{
		IP:         "127.0.0.0",
		ISOCode:    "US",
		Country:    "United States",
		City:       "New Haven",
		State:      "CT",
		StateName:  "Connecticut",
		PostalCode: "06510",
		Lat:        41.31,
		Lon:        -72.92,
		Timezone:   "America/New_York",
		Continent:  "NA",
		Currency:   "USD",
		Default:    true,
	}
}
