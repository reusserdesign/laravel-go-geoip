package geoip

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/httpclient"
)

// IPGeoLocation is the ipgeolocation service: ipgeolocation.io's ipgeo
// endpoint. The whole answer is kept in the location's Extra, as
// torann/geoip keeps it.
type IPGeoLocation struct {
	config IPGeoLocationConfig
}

// NewIPGeoLocation returns the service for cfg.
func NewIPGeoLocation(cfg IPGeoLocationConfig) *IPGeoLocation {
	return &IPGeoLocation{config: cfg}
}

// Locate asks ipgeolocation.io for ip.
func (s *IPGeoLocation) Locate(ctx context.Context, ip string) (*Location, error) {
	query := url.Values{"ip": {ip}, "lang": {cmp.Or(s.config.Lang, "en")}}
	if s.config.Key != "" {
		query.Set("apiKey", s.config.Key)
	}
	raw, err := getJSON(ctx, httpclient.Query(query),
		endpoint(s.config.Endpoint, "https://api.ipgeolocation.io/")+"ipgeo")
	if err != nil {
		return nil, err
	}

	return &Location{
		IP:         cmp.Or(text(raw, "ip"), ip),
		ISOCode:    text(raw, "country_code2", "country_code"),
		Country:    text(raw, "country_name"),
		City:       text(raw, "city"),
		State:      stateCode(text(raw, "state_code")),
		StateName:  text(raw, "state_prov"),
		PostalCode: text(raw, "zipcode"),
		Lat:        number(raw, "latitude"),
		Lon:        number(raw, "longitude"),
		Timezone:   text(raw, "time_zone.name"),
		Continent:  text(raw, "continent_code"),
		Currency:   text(raw, "currency.code"),
		Extra:      raw,
	}, nil
}

// stateCode returns ipgeolocation's state_code, such as US-CA, without its
// country, as the other services give it.
func stateCode(code string) string {
	if _, state, ok := strings.Cut(code, "-"); ok {
		return state
	}

	return code
}

// IPData is the ipdata service: ipdata.co.
type IPData struct {
	config IPDataConfig
}

// NewIPData returns the service for cfg.
func NewIPData(cfg IPDataConfig) *IPData {
	return &IPData{config: cfg}
}

// Locate asks ipdata.co for ip.
func (s *IPData) Locate(ctx context.Context, ip string) (*Location, error) {
	raw, err := getJSON(ctx, httpclient.QueryParam("api-key", s.config.Key),
		endpoint(s.config.Endpoint, "https://api.ipdata.co/")+url.PathEscape(ip))
	if err != nil {
		return nil, err
	}

	return &Location{
		IP:         ip,
		ISOCode:    text(raw, "country_code"),
		Country:    text(raw, "country_name"),
		City:       text(raw, "city"),
		State:      text(raw, "region_code"),
		StateName:  text(raw, "region"),
		PostalCode: text(raw, "postal"),
		Lat:        number(raw, "latitude"),
		Lon:        number(raw, "longitude"),
		Timezone:   text(raw, "time_zone.name"),
		Continent:  text(raw, "continent_code"),
		Currency:   text(raw, "currency.code"),
	}, nil
}

// IPFinder is the ipfinder service: ipfinder.io. The whole answer is kept in
// the location's Extra, as torann/geoip keeps it.
type IPFinder struct {
	config IPFinderConfig
}

// NewIPFinder returns the service for cfg.
func NewIPFinder(cfg IPFinderConfig) *IPFinder {
	return &IPFinder{config: cfg}
}

// Locate asks ipfinder.io for ip.
func (s *IPFinder) Locate(ctx context.Context, ip string) (*Location, error) {
	raw, err := getJSON(ctx,
		httpclient.UserAgent("Laravel-GeoIP-Torann").QueryParam("token", s.config.Key),
		endpoint(s.config.Endpoint, "https://api.ipfinder.io/v1/")+url.PathEscape(ip))
	if err != nil {
		return nil, err
	}

	return &Location{
		IP:         cmp.Or(text(raw, "ip"), ip),
		ISOCode:    text(raw, "country_code"),
		Country:    text(raw, "country_name"),
		City:       text(raw, "city"),
		State:      text(raw, "region_code"),
		StateName:  text(raw, "region_name", "region"),
		PostalCode: text(raw, "zip_code", "zip", "postal"),
		Lat:        number(raw, "latitude", "location.latitude"),
		Lon:        number(raw, "longitude", "location.longitude"),
		Timezone:   text(raw, "timezone", "time_zone.name", "time_zone"),
		Continent:  text(raw, "continent_code"),
		Currency:   text(raw, "currency.code", "currency"),
		Extra:      raw,
	}, nil
}

// endpoint returns configured, or else fallback, ending in a slash.
func endpoint(configured, fallback string) string {
	return strings.TrimRight(cmp.Or(configured, fallback), "/") + "/"
}

// getJSON sends a GET with client and returns the JSON object answered,
// failing on an error status with the service's message when it gave one.
func getJSON(ctx context.Context, client *httpclient.Client, target string) (map[string]any, error) {
	res, err := client.AcceptJSON().Get(ctx, target)
	if err != nil {
		return nil, fmt.Errorf("geoip: request failed (%w)", err)
	}
	raw, decodeErr := res.JSON[map[string]any]()
	if res.Failed() {
		if message := text(raw, "message", "error.message", "error"); message != "" {
			return nil, fmt.Errorf("geoip: request failed (%d: %s)", res.Status, message)
		}

		return nil, fmt.Errorf("geoip: request failed (%d %s)", res.Status, strings.TrimSpace(res.Text()))
	}
	if decodeErr != nil {
		return nil, fmt.Errorf("geoip: request failed (%w)", decodeErr)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("geoip: request failed (an empty answer)")
	}

	return raw, nil
}
