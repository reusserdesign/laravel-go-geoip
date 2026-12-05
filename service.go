package geoip

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// Service looks addresses up: torann/geoip's ServiceInterface. Write one to
// use a provider the package doesn't include, and add it to
// Config.Services.Custom under the name GEOIP_SERVICE selects:
//
//	geoip.New(func(cfg *geoip.Config) {
//		cfg.Services.Custom["mine"] = MyService{}
//	})
//
// Locate is only called with public addresses. Return an error when the
// address can't be located, and the lookup returns the default location.
// A Service must be safe for concurrent use.
type Service interface {
	Locate(ctx context.Context, ip string) (*Location, error)
}

// Updater is implemented by a service that can update its data, which
// geoip:update runs, such as maxmind_database downloading a new database.
// Update returns a message saying what was updated.
type Updater interface {
	Update(ctx context.Context) (string, error)
}

// ErrNoService is returned by lookups while GEOIP_SERVICE is empty, as
// torann/geoip throws "No GeoIP service is configured.".
var ErrNoService = errors.New("geoip: no GeoIP service is configured: set GEOIP_SERVICE")

// ErrAddressNotFound is returned by a service that has no location for an
// address, such as a MaxMind database without it.
var ErrAddressNotFound = errors.New("geoip: the address is not in the database")

// builtIn returns the built-in services made from s.
func (s *Services) builtIn() map[string]Service {
	return map[string]Service{
		MaxMindDatabaseService: NewMaxMindDatabase(s.MaxMindDatabase),
		MaxMindAPIService:      NewMaxMindAPI(s.MaxMindAPI),
		IPApiService:           NewIPApi(s.IPApi),
		IPGeoLocationService:   NewIPGeoLocation(s.IPGeoLocation),
		IPDataService:          NewIPData(s.IPData),
		IPFinderService:        NewIPFinder(s.IPFinder),
	}
}

// field returns the value at path in a decoded JSON object, where path is
// keys joined by dots, such as time_zone.name.
func field(raw map[string]any, path string) (any, bool) {
	var value any = raw
	for key := range strings.SplitSeq(path, ".") {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		if value, ok = object[key]; !ok || value == nil {
			return nil, false
		}
	}

	return value, true
}

// text returns the first of paths that holds a string or number, as a
// string.
func text(raw map[string]any, paths ...string) string {
	for _, path := range paths {
		switch value, _ := field(raw, path); value := value.(type) {
		case string:
			if value != "" {
				return value
			}
		case float64:
			return strconv.FormatFloat(value, 'f', -1, 64)
		}
	}

	return ""
}

// number returns the first of paths that holds a number, or a string that
// parses as one.
func number(raw map[string]any, paths ...string) float64 {
	for _, path := range paths {
		switch value, _ := field(raw, path); value := value.(type) {
		case float64:
			return value
		case string:
			if n, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				return n
			}
		}
	}

	return 0
}
