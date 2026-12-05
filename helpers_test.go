package geoip_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	geoip "github.com/reusserdesign/laravel-go-geoip"
)

// newApp builds a host application with the package installed, changed by
// configure, and a route that locates ?ip= or the client.
func newApp(t testing.TB, configure func(cfg *geoip.Config), with ...laraveltest.Option) (*laraveltest.Client, *geoip.GeoIP) {
	t.Helper()

	var changes []func(cfg *geoip.Config)
	if configure != nil {
		changes = append(changes, configure)
	}
	g := geoip.New(changes...)
	client := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{g},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, _ *config.Config) {
				route.Get("/where", func(r *web.Request) *web.Response {
					location, err := geoip.Locate(r, r.URL.Query().Get("ip"))
					if err != nil {
						return web.Fail(err)
					}

					return web.JSON(location)
				})
				route.Get("/client-ip", func(r *web.Request) *web.Response {
					return web.Text(geoip.From(r).ClientIP(r))
				})
			},
		},
	}, with...)

	return client, g
}

// withDatabase points the maxmind_database service at a test database and
// selects it.
func withDatabase(t testing.TB) func(cfg *geoip.Config) {
	t.Helper()
	path := writeDatabase(t, filepath.Join(t.TempDir(), "geoip.mmdb"))

	return func(cfg *geoip.Config) {
		cfg.Service = geoip.MaxMindDatabaseService
		cfg.Services.MaxMindDatabase.DatabasePath = path
	}
}

// writeDatabase writes a small GeoIP2 City database to path and returns
// path. It holds:
//
//	81.2.69.142/31   London, England, United Kingdom
//	89.160.20.112/28 Sweden, without a city or subdivision
//	2001:480::/32    Minneapolis, Minnesota, United States
func writeDatabase(t testing.TB, path string) string {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{
		DatabaseType: "GeoIP2-City",
		Description:  map[string]string{"en": "laravel-go-geoip test database"},
		Languages:    []string{"en", "de"},
		RecordSize:   24,
	})
	if err != nil {
		t.Fatal(err)
	}
	insert := func(cidr string, record mmdbtype.Map) {
		_, network, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		if err := tree.Insert(network, record); err != nil {
			t.Fatal(err)
		}
	}
	names := func(pairs ...string) mmdbtype.Map {
		m := mmdbtype.Map{}
		for i := 0; i < len(pairs); i += 2 {
			m[mmdbtype.String(pairs[i])] = mmdbtype.String(pairs[i+1])
		}

		return mmdbtype.Map{"names": m}
	}
	with := func(base mmdbtype.Map, key string, value mmdbtype.DataType) mmdbtype.Map {
		base[mmdbtype.String(key)] = value

		return base
	}

	insert("81.2.69.142/31", mmdbtype.Map{
		"city":      names("en", "London", "de", "London"),
		"continent": with(names("en", "Europe"), "code", mmdbtype.String("EU")),
		"country":   with(names("en", "United Kingdom", "de", "Vereinigtes Königreich"), "iso_code", mmdbtype.String("GB")),
		"location": mmdbtype.Map{
			"latitude":  mmdbtype.Float64(51.5142),
			"longitude": mmdbtype.Float64(-0.0931),
			"time_zone": mmdbtype.String("Europe/London"),
		},
		"postal": mmdbtype.Map{"code": mmdbtype.String("EC1A")},
		"subdivisions": mmdbtype.Slice{
			with(names("en", "England", "de", "England"), "iso_code", mmdbtype.String("ENG")),
			with(names("en", "City of London"), "iso_code", mmdbtype.String("LND")),
		},
	})
	insert("89.160.20.112/28", mmdbtype.Map{
		"continent": with(names("en", "Europe"), "code", mmdbtype.String("EU")),
		"country":   with(names("en", "Sweden", "de", "Schweden"), "iso_code", mmdbtype.String("SE")),
		"location": mmdbtype.Map{
			"latitude":  mmdbtype.Float64(59.3247),
			"longitude": mmdbtype.Float64(18.056),
			"time_zone": mmdbtype.String("Europe/Stockholm"),
		},
	})
	insert("2001:480::/32", mmdbtype.Map{
		"city":      names("en", "Minneapolis"),
		"continent": with(names("en", "North America"), "code", mmdbtype.String("NA")),
		"country":   with(names("en", "United States", "de", "USA"), "iso_code", mmdbtype.String("US")),
		"location": mmdbtype.Map{
			"latitude":  mmdbtype.Float64(44.9759),
			"longitude": mmdbtype.Float64(-93.2166),
			"time_zone": mmdbtype.String("America/Chicago"),
		},
		"postal":       mmdbtype.Map{"code": mmdbtype.String("55401")},
		"subdivisions": mmdbtype.Slice{with(names("en", "Minnesota"), "iso_code", mmdbtype.String("MN"))},
	})

	var buf bytes.Buffer
	if _, err := tree.WriteTo(&buf); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}

	return path
}

// tarball returns a .tar.gz holding files, by name, as MaxMind's downloads
// do.
func tarball(t testing.TB, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	archive := tar.NewWriter(gz)
	if err := archive.WriteHeader(&tar.Header{Name: "GeoLite2-City_20261201/", Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := archive.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	return buf.Bytes()
}
