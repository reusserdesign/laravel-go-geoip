package geoip_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/laraveltest"

	geoip "github.com/reusserdesign/laravel-go-geoip"
)

// fakeAPI is a web service under test: it records requests and answers
// each with answer.
type fakeAPI struct {
	*httptest.Server

	mu       sync.Mutex
	requests []*http.Request
}

func newFakeAPI(t testing.TB, answer func(w http.ResponseWriter, r *http.Request)) *fakeAPI {
	t.Helper()
	api := &fakeAPI{}
	api.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.mu.Lock()
		api.requests = append(api.requests, r.Clone(context.Background()))
		api.mu.Unlock()
		answer(w, r)
	}))
	t.Cleanup(api.Close)

	return api
}

func (api *fakeAPI) last(t testing.TB) *http.Request {
	t.Helper()
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.requests) == 0 {
		t.Fatal("the service wasn't called")
	}

	return api.requests[len(api.requests)-1]
}

func answerJSON(status int, body any) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		json.MarshalWrite(w, body)
	}
}

func locate(t testing.TB, client *laraveltest.Client, g *geoip.GeoIP, ip string) *geoip.Location {
	t.Helper()
	location, err := g.Location(client.Context(), ip)
	if err != nil {
		t.Fatal(err)
	}

	return location
}

func TestTheMaxMindWebServiceLocatesAddresses(t *testing.T) {
	api := newFakeAPI(t, answerJSON(200, map[string]any{
		"city":         map[string]any{"names": map[string]string{"en": "London", "fr": "Londres"}},
		"continent":    map[string]any{"code": "EU"},
		"country":      map[string]any{"iso_code": "GB", "names": map[string]string{"en": "United Kingdom", "fr": "Royaume-Uni"}},
		"location":     map[string]any{"latitude": 51.5142, "longitude": -0.0931, "time_zone": "Europe/London"},
		"postal":       map[string]any{"code": "EC1A"},
		"subdivisions": []any{map[string]any{"iso_code": "ENG", "names": map[string]string{"en": "England"}}},
		"traits":       map[string]any{"ip_address": "81.2.69.142"},
	}))
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.MaxMindAPIService
		cfg.Services.MaxMindAPI.UserID = "42"
		cfg.Services.MaxMindAPI.LicenseKey = "secret"
		cfg.Services.MaxMindAPI.Locales = []string{"fr", "en"}
		cfg.Services.MaxMindAPI.Endpoint = api.URL + "/geoip/v2.1/city/"
	})

	location := locate(t, client, g, "81.2.69.142")

	if location.City != "Londres" || location.Country != "Royaume-Uni" || location.State != "ENG" || location.StateName != "England" ||
		location.Lat != 51.5142 || location.Timezone != "Europe/London" || location.Continent != "EU" || location.Currency != "GBP" || location.Default {
		t.Errorf("got %+v", location)
	}
	if l := location.Localizations["en"]; l.City != "London" {
		t.Errorf("Localizations = %+v", location.Localizations)
	}
	r := api.last(t)
	if user, pass, ok := r.BasicAuth(); !ok || user != "42" || pass != "secret" {
		t.Errorf("basic auth = %q %q %v", user, pass, ok)
	}
	if r.URL.Path != "/geoip/v2.1/city/81.2.69.142" {
		t.Errorf("path = %q", r.URL.Path)
	}
}

func TestTheMaxMindWebServicesErrors(t *testing.T) {
	notFound := newFakeAPI(t, answerJSON(404, map[string]string{"code": "IP_ADDRESS_NOT_FOUND", "error": "not in database"}))
	unauthorized := newFakeAPI(t, answerJSON(401, map[string]string{"code": "AUTHORIZATION_INVALID", "error": "bad key"}))

	service := geoip.NewMaxMindAPI(geoip.MaxMindAPIConfig{Endpoint: notFound.URL})
	client, _ := newApp(t, nil)
	if _, err := service.Locate(client.Context(), "8.8.8.8"); !errors.Is(err, geoip.ErrAddressNotFound) {
		t.Errorf("not found: %v", err)
	}
	service = geoip.NewMaxMindAPI(geoip.MaxMindAPIConfig{Endpoint: unauthorized.URL})
	if _, err := service.Locate(client.Context(), "8.8.8.8"); err == nil || !strings.Contains(err.Error(), "AUTHORIZATION_INVALID: bad key") {
		t.Errorf("unauthorized: %v", err)
	}
}

func TestIPApiLocatesAddresses(t *testing.T) {
	api := newFakeAPI(t, answerJSON(200, map[string]any{
		"status": "success", "country": "United States", "countryCode": "US", "region": "CA",
		"regionName": "California", "city": "Mountain View", "zip": "94043", "lat": 37.4192, "lon": -122.0574,
		"timezone": "America/Los_Angeles", "continentCode": "NA",
	}))
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.IPApiService
		cfg.Services.IPApi.Endpoint = api.URL
	})

	location := locate(t, client, g, "8.8.8.8")

	if location.ISOCode != "US" || location.City != "Mountain View" || location.State != "CA" || location.StateName != "California" ||
		location.PostalCode != "94043" || location.Lon != -122.0574 || location.Continent != "NA" || location.Currency != "USD" {
		t.Errorf("got %+v", location)
	}
	r := api.last(t)
	if r.URL.Path != "/json/8.8.8.8" || r.URL.Query().Get("fields") != "2146815" || r.URL.Query().Get("lang") != "en" || r.URL.Query().Has("key") {
		t.Errorf("request = %s", r.URL)
	}
	if r.UserAgent() != "Laravel-GeoIP" {
		t.Errorf("User-Agent = %q", r.UserAgent())
	}
}

func TestIPApiSendsAProKey(t *testing.T) {
	api := newFakeAPI(t, answerJSON(200, map[string]any{"status": "success", "countryCode": "US"}))
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.IPApiService
		cfg.Services.IPApi.Endpoint = api.URL
		cfg.Services.IPApi.Key = "pro-key"
	})

	locate(t, client, g, "8.8.8.8")
	if got := api.last(t).URL.Query().Get("key"); got != "pro-key" {
		t.Errorf("key = %q", got)
	}
}

func TestIPApiFailuresGetTheDefaultLocation(t *testing.T) {
	api := newFakeAPI(t, answerJSON(200, map[string]any{"status": "fail", "message": "reserved range"}))
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.IPApiService
		cfg.Services.IPApi.Endpoint = api.URL
	})

	if location := locate(t, client, g, "8.8.8.8"); !location.Default {
		t.Errorf("got %+v", location)
	}
	service := geoip.NewIPApi(geoip.IPApiConfig{Endpoint: api.URL})
	if _, err := service.Locate(client.Context(), "8.8.8.8"); err == nil || !strings.Contains(err.Error(), "reserved range") {
		t.Errorf("Locate = %v", err)
	}
}

func TestIPApiReadsContinentsFromTheFileGeoIPUpdateWrites(t *testing.T) {
	csv := newFakeAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("iso 3166 country,continent code\nUS,NA\nGB,EU\n\n"))
	})
	api := newFakeAPI(t, answerJSON(200, map[string]any{"status": "success", "countryCode": "GB", "country": "United Kingdom"}))
	path := filepath.Join(t.TempDir(), "app", "continents.json")
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.IPApiService
		cfg.Services.IPApi.Endpoint = api.URL
		cfg.Services.IPApi.ContinentPath = path
		cfg.Services.IPApi.ContinentURL = csv.URL
	})

	if location := locate(t, client, g, "81.2.69.142"); location.Continent != "Unknown" {
		t.Errorf("before the update, Continent = %q", location.Continent)
	}
	client.Command("geoip:clear").AssertSuccessful()
	client.Command("geoip:update").AssertSuccessful().AssertErrorOutputContains("Continent file (" + path + ") updated.")
	if location := locate(t, client, g, "81.2.69.142"); location.Continent != "EU" {
		t.Errorf("after the update, Continent = %q", location.Continent)
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != `{"GB":"EU","US":"NA"}` && string(raw) != `{"US":"NA","GB":"EU"}` {
		t.Errorf("the file holds %s, %v", raw, err)
	}
	// A new service reads the file.
	service := geoip.NewIPApi(geoip.IPApiConfig{Endpoint: api.URL, ContinentPath: path})
	if location, err := service.Locate(client.Context(), "81.2.69.142"); err != nil || location.Continent != "EU" {
		t.Errorf("got %+v, %v", location, err)
	}
}

func TestIPGeoLocationLocatesAddresses(t *testing.T) {
	api := newFakeAPI(t, answerJSON(200, map[string]any{
		"ip": "8.8.8.8", "continent_code": "NA", "country_code2": "US", "country_name": "United States",
		"state_prov": "California", "state_code": "US-CA", "city": "Mountain View", "zipcode": "94043-1351",
		"latitude": "37.42240", "longitude": "-122.08421", "isp": "Google LLC",
		"time_zone": map[string]any{"name": "America/Los_Angeles", "offset": -8},
		"currency":  map[string]any{"code": "USD", "name": "US Dollar"},
	}))
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.IPGeoLocationService
		cfg.Services.IPGeoLocation.Endpoint = api.URL
		cfg.Services.IPGeoLocation.Key = "geo-key"
	})

	location := locate(t, client, g, "8.8.8.8")

	if location.ISOCode != "US" || location.State != "CA" || location.StateName != "California" || location.PostalCode != "94043-1351" ||
		location.Lat != 37.4224 || location.Lon != -122.08421 || location.Timezone != "America/Los_Angeles" || location.Currency != "USD" {
		t.Errorf("got %+v", location)
	}
	if location.Extra["isp"] != "Google LLC" {
		t.Errorf("Extra = %v", location.Extra)
	}
	q := api.last(t).URL.Query()
	if api.last(t).URL.Path != "/ipgeo" || q.Get("apiKey") != "geo-key" || q.Get("ip") != "8.8.8.8" || q.Get("lang") != "en" {
		t.Errorf("request = %s", api.last(t).URL)
	}
}

func TestIPGeoLocationsErrorsAreReported(t *testing.T) {
	api := newFakeAPI(t, answerJSON(401, map[string]any{"message": "Provided API key is not valid."}))
	client, _ := newApp(t, nil)

	service := geoip.NewIPGeoLocation(geoip.IPGeoLocationConfig{Endpoint: api.URL})
	if _, err := service.Locate(client.Context(), "8.8.8.8"); err == nil || !strings.Contains(err.Error(), "401: Provided API key is not valid.") {
		t.Errorf("Locate = %v", err)
	}
}

func TestIPDataLocatesAddresses(t *testing.T) {
	api := newFakeAPI(t, answerJSON(200, map[string]any{
		"ip": "8.8.8.8", "city": "Mountain View", "region": "California", "region_code": "CA",
		"country_name": "United States", "country_code": "US", "continent_code": "NA", "postal": "94043",
		"latitude": 37.386, "longitude": -122.0838,
		"time_zone": map[string]any{"name": "America/Los_Angeles"},
		"currency":  map[string]any{"code": "USD"},
	}))
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.IPDataService
		cfg.Services.IPData.Endpoint = api.URL
		cfg.Services.IPData.Key = "data-key"
	})

	location := locate(t, client, g, "8.8.8.8")

	if location.City != "Mountain View" || location.State != "CA" || location.StateName != "California" || location.PostalCode != "94043" ||
		location.Lat != 37.386 || location.Timezone != "America/Los_Angeles" || location.Continent != "NA" || location.Currency != "USD" || location.Extra != nil {
		t.Errorf("got %+v", location)
	}
	if r := api.last(t); r.URL.Path != "/8.8.8.8" || r.URL.Query().Get("api-key") != "data-key" {
		t.Errorf("request = %s", r.URL)
	}
}

func TestIPDataErrorsGetTheDefaultLocation(t *testing.T) {
	api := newFakeAPI(t, answerJSON(403, map[string]any{"message": "You have either exceeded your quota or that API key does not exist."}))
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.IPDataService
		cfg.Services.IPData.Endpoint = api.URL
	})

	if location := locate(t, client, g, "8.8.8.8"); !location.Default {
		t.Errorf("got %+v", location)
	}
	service := geoip.NewIPData(geoip.IPDataConfig{Endpoint: api.URL})
	if _, err := service.Locate(client.Context(), "8.8.8.8"); err == nil || !strings.Contains(err.Error(), "exceeded your quota") {
		t.Errorf("Locate = %v", err)
	}
}

func TestIPFinderLocatesAddresses(t *testing.T) {
	api := newFakeAPI(t, answerJSON(200, map[string]any{
		"ip": "1.0.0.0", "type": "IPV4", "continent_code": "OC", "country_code": "AU",
		"country_name": "Australia", "region_name": "Queensland", "region_code": "QLD", "city": "South Brisbane",
		"zip_code": "4101", "latitude": "-27.4748", "longitude": "153.017", "timezone": "Australia/Brisbane",
		"currency": map[string]any{"code": "AUD"},
	}))
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.IPFinderService
		cfg.Services.IPFinder.Endpoint = api.URL + "/v1/"
		cfg.Services.IPFinder.Key = "finder-key"
	})

	location := locate(t, client, g, "1.0.0.0")

	if location.ISOCode != "AU" || location.City != "South Brisbane" || location.State != "QLD" || location.StateName != "Queensland" ||
		location.PostalCode != "4101" || location.Lat != -27.4748 || location.Timezone != "Australia/Brisbane" || location.Continent != "OC" || location.Currency != "AUD" {
		t.Errorf("got %+v", location)
	}
	if location.Extra["type"] != "IPV4" {
		t.Errorf("Extra = %v", location.Extra)
	}
	r := api.last(t)
	if r.URL.Path != "/v1/1.0.0.0" || r.URL.Query().Get("token") != "finder-key" || r.UserAgent() != "Laravel-GeoIP-Torann" {
		t.Errorf("request = %s, %q", r.URL, r.UserAgent())
	}
}

func TestAnEmptyOrBrokenAnswerFails(t *testing.T) {
	empty := newFakeAPI(t, answerJSON(200, map[string]any{}))
	broken := newFakeAPI(t, func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>")) })
	client, _ := newApp(t, nil)

	for name, service := range map[string]geoip.Service{
		"empty ipfinder":  geoip.NewIPFinder(geoip.IPFinderConfig{Endpoint: empty.URL}),
		"broken ipfinder": geoip.NewIPFinder(geoip.IPFinderConfig{Endpoint: broken.URL}),
		"broken ipapi":    geoip.NewIPApi(geoip.IPApiConfig{Endpoint: broken.URL}),
		"broken maxmind":  geoip.NewMaxMindAPI(geoip.MaxMindAPIConfig{Endpoint: broken.URL}),
	} {
		if _, err := service.Locate(client.Context(), "8.8.8.8"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestAnUnreachableServiceGetsTheDefaultLocation(t *testing.T) {
	api := newFakeAPI(t, answerJSON(200, map[string]any{}))
	api.Close()
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.IPDataService
		cfg.Services.IPData.Endpoint = api.URL
	})

	if location := locate(t, client, g, "8.8.8.8"); !location.Default {
		t.Errorf("got %+v", location)
	}
}
