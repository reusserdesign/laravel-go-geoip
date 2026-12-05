package geoip_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	geoip "github.com/reusserdesign/laravel-go-geoip"
)

func TestTheMaxMindDatabaseLocatesAddresses(t *testing.T) {
	client, g := newApp(t, withDatabase(t))

	location, err := g.Location(client.Context(), "81.2.69.142")
	if err != nil {
		t.Fatal(err)
	}
	want := geoip.Location{
		IP: "81.2.69.142", ISOCode: "GB", Country: "United Kingdom", City: "London",
		State: "LND", StateName: "City of London", PostalCode: "EC1A",
		Lat: 51.5142, Lon: -0.0931, Timezone: "Europe/London", Continent: "EU", Currency: "GBP",
	}
	got := *location
	got.Localizations = nil
	if got.IP != want.IP || got.ISOCode != want.ISOCode || got.Country != want.Country || got.City != want.City ||
		got.State != want.State || got.StateName != want.StateName || got.PostalCode != want.PostalCode ||
		got.Lat != want.Lat || got.Lon != want.Lon || got.Timezone != want.Timezone ||
		got.Continent != want.Continent || got.Currency != want.Currency || got.Default || got.Cached {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if l := location.Localizations["en"]; l.Country != "United Kingdom" || l.City != "London" || l.StateName != "City of London" {
		t.Errorf("Localizations = %+v", location.Localizations)
	}
}

func TestTheMaxMindDatabaseLocatesIPv6Addresses(t *testing.T) {
	client, g := newApp(t, withDatabase(t))

	location, err := g.Location(client.Context(), "2001:480::10")
	if err != nil {
		t.Fatal(err)
	}
	if location.City != "Minneapolis" || location.State != "MN" || location.Currency != "USD" || location.Default {
		t.Errorf("got %+v", location)
	}
}

func TestTheMaxMindDatabaseNamesPlacesInTheFirstLocaleThatHasThem(t *testing.T) {
	database := withDatabase(t)
	client, g := newApp(t, func(cfg *geoip.Config) {
		database(cfg)
		cfg.Services.MaxMindDatabase.Locales = []string{"de", "en"}
	})

	location, err := g.Location(client.Context(), "81.2.69.143")
	if err != nil {
		t.Fatal(err)
	}
	// German names where there are some, and English where there are none.
	if location.Country != "Vereinigtes Königreich" || location.StateName != "City of London" {
		t.Errorf("got %+v", location)
	}
	if de := location.Localizations["de"]; de.Country != "Vereinigtes Königreich" || de.StateName != "" {
		t.Errorf("Localizations[de] = %+v", de)
	}
	if len(location.Localizations) != 2 {
		t.Errorf("Localizations = %+v", location.Localizations)
	}
}

func TestTheMaxMindDatabaseLeavesOutWhatARecordLacks(t *testing.T) {
	client, g := newApp(t, withDatabase(t))

	location, err := g.Location(client.Context(), "89.160.20.115")
	if err != nil {
		t.Fatal(err)
	}
	if location.Country != "Sweden" || location.City != "" || location.State != "" || location.Currency != "SEK" {
		t.Errorf("got %+v", location)
	}
}

func TestAnAddressNotInTheDatabaseGetsTheDefaultLocation(t *testing.T) {
	client, g := newApp(t, withDatabase(t))

	location, err := g.Location(client.Context(), "8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	if !location.Default || location.City != "New Haven" {
		t.Errorf("got %+v", location)
	}

	service, _ := g.Service()
	if _, err := service.Locate(context.Background(), "8.8.8.8"); !errors.Is(err, geoip.ErrAddressNotFound) {
		t.Errorf("Locate = %v, want ErrAddressNotFound", err)
	}
}

func TestAMissingDatabaseGetsTheDefaultLocation(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.mmdb")
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.MaxMindDatabaseService
		cfg.Services.MaxMindDatabase.DatabasePath = missing
	})

	location, err := g.Location(client.Context(), "81.2.69.142")
	if err != nil {
		t.Fatal(err)
	}
	if !location.Default {
		t.Errorf("got %+v", location)
	}
	service := geoip.NewMaxMindDatabase(geoip.MaxMindDatabaseConfig{DatabasePath: missing})
	if _, err := service.Locate(context.Background(), "81.2.69.142"); err == nil || !strings.Contains(err.Error(), "geoip:update") {
		t.Errorf("Locate = %v", err)
	}
}

func TestTheUpdateCommandDownloadsTheDatabase(t *testing.T) {
	database, err := os.ReadFile(writeDatabase(t, filepath.Join(t.TempDir(), "source.mmdb")))
	if err != nil {
		t.Fatal(err)
	}
	archive := tarball(t, map[string][]byte{
		"GeoLite2-City_20261201/COPYRIGHT.txt":      []byte("Database and Contents Copyright (c) MaxMind, Inc."),
		"GeoLite2-City_20261201/GeoLite2-City.mmdb": database,
	})
	var query string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.Write(archive)
	}))
	t.Cleanup(server.Close)

	path := filepath.Join(t.TempDir(), "app", "geoip.mmdb")
	client, g := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.MaxMindDatabaseService
		cfg.Services.MaxMindDatabase.DatabasePath = path
		cfg.Services.MaxMindDatabase.UpdateURL = server.URL + "/geoip_download?edition_id=GeoLite2-City&suffix=tar.gz"
	})

	// Before the update there's no database...
	if location, _ := g.Location(client.Context(), "81.2.69.142"); !location.Default {
		t.Fatalf("got %+v before the update", location)
	}
	client.Command("geoip:update").AssertSuccessful().
		AssertErrorOutputContains("Updating...").
		AssertErrorOutputContains("Database file (" + path + ") updated.")
	// ...and after it, lookups use the new one.
	location, err := g.Location(client.Context(), "81.2.69.142")
	if err != nil || location.Default || location.City != "London" {
		t.Errorf("got %+v, %v after the update", location, err)
	}
	if query != "edition_id=GeoLite2-City&suffix=tar.gz" {
		t.Errorf("query = %q", query)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("left behind %v", entries)
	}
}

func TestTheUpdateCommandNeedsALicenseKey(t *testing.T) {
	client, _ := newApp(t, func(cfg *geoip.Config) {
		cfg.Service = geoip.MaxMindDatabaseService
		cfg.Services.MaxMindDatabase.DatabasePath = filepath.Join(t.TempDir(), "geoip.mmdb")
	})

	client.Command("geoip:update").AssertFailed().AssertErrorOutputContains("MAXMIND_LICENSE_KEY")
}

func TestTheUpdateCommandRefusesBadDownloads(t *testing.T) {
	good := writeDatabase(t, filepath.Join(t.TempDir(), "good.mmdb"))
	for name, test := range map[string]struct {
		status int
		body   []byte
		want   string
	}{
		"an error status":   {status: 401, body: []byte("Invalid license key"), want: "401"},
		"not an archive":    {status: 200, body: []byte("<html>"), want: "isn't a .tar.gz"},
		"no database":       {status: 200, body: tarball(t, map[string][]byte{"x/README.txt": []byte("hi")}), want: "could not be found"},
		"a broken database": {status: 200, body: tarball(t, map[string][]byte{"x/GeoLite2-City.mmdb": []byte("nope")}), want: "doesn't open"},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				w.Write(test.body)
			}))
			t.Cleanup(server.Close)
			path := filepath.Join(t.TempDir(), "geoip.mmdb")
			original, _ := os.ReadFile(good)
			os.WriteFile(path, original, 0o644)
			client, g := newApp(t, func(cfg *geoip.Config) {
				cfg.Service = geoip.MaxMindDatabaseService
				cfg.Services.MaxMindDatabase.DatabasePath = path
				cfg.Services.MaxMindDatabase.UpdateURL = server.URL
			})

			client.Command("geoip:update").AssertFailed().AssertErrorOutputContains(test.want)
			// The database in place is kept.
			if location, _ := g.Location(client.Context(), "81.2.69.142"); location.City != "London" {
				t.Errorf("got %+v", location)
			}
		})
	}
}
