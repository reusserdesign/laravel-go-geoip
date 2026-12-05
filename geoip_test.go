package geoip_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/cache"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"

	geoip "github.com/reusserdesign/laravel-go-geoip"
)

// countingService answers every lookup with a location in Ohio and counts
// them.
type countingService struct {
	calls atomic.Int64
	err   error
}

func (s *countingService) Locate(_ context.Context, ip string) (*geoip.Location, error) {
	s.calls.Add(1)
	if s.err != nil {
		return nil, s.err
	}

	return &geoip.Location{IP: ip, ISOCode: "US", Country: "United States", City: "Columbus", State: "OH", Continent: "NA"}, nil
}

func withService(service geoip.Service, change ...func(cfg *geoip.Config)) func(cfg *geoip.Config) {
	return func(cfg *geoip.Config) {
		cfg.Services.Custom["counting"] = service
		cfg.Service = "counting"
		for _, c := range change {
			c(cfg)
		}
	}
}

func TestTheDefaultsFollowTorannGeoIPsConfig(t *testing.T) {
	_, g := newApp(t, nil)
	cfg := g.Config()

	if !cfg.LogFailures || !cfg.IncludeCurrency || cfg.Service != "" || cfg.Cache != geoip.CacheAll {
		t.Errorf("got %+v", cfg)
	}
	if len(cfg.CacheTags) != 1 || cfg.CacheTags[0] != "torann-geoip-location" {
		t.Errorf("CacheTags = %v", cfg.CacheTags)
	}
	if cfg.CacheExpires != 30*time.Second {
		t.Errorf("CacheExpires = %v", cfg.CacheExpires)
	}
	if !strings.HasSuffix(cfg.Services.MaxMindDatabase.DatabasePath, "storage/app/geoip.mmdb") {
		t.Errorf("DatabasePath = %q", cfg.Services.MaxMindDatabase.DatabasePath)
	}
	if got := cfg.Services.MaxMindDatabase.Locales; len(got) != 1 || got[0] != "en" {
		t.Errorf("Locales = %v", got)
	}
	if !reflect.DeepEqual(cfg.DefaultLocation, geoip.DefaultLocation()) {
		t.Errorf("DefaultLocation = %+v", cfg.DefaultLocation)
	}
}

func TestTheEnvironmentSetsTheConfig(t *testing.T) {
	_, g := newApp(t, nil, laraveltest.Env(map[string]string{
		"GEOIP_LOG_FAILURES":     "false",
		"GEOIP_INCLUDE_CURRENCY": "off",
		"GEOIP_SERVICE":          "ipdata",
		"GEOIP_CACHE":            "SOME",
		"GEOIP_CACHE_TAGS":       "geo, places",
		"GEOIP_CACHE_EXPIRES":    "600",
		"GEOIP_CACHE_STORE":      "memory",
		"GEOIP_DATABASE_PATH":    "/srv/geo.mmdb",
		"GEOIP_LOCALES":          "de,en",
		"GEOIP_TRUST_HEADERS":    "true",
		"MAXMIND_LICENSE_KEY":    "license",
		"MAXMIND_USER_ID":        "42",
		"IPDATA_API_KEY":         "ipdata-key",
		"IPGEOLOCATION_KEY":      "ipgeo-key",
		"IPFINDER_API_KEY":       "ipfinder-key",
		"IPAPI_KEY":              "ipapi-key",
	}))
	cfg := g.Config()

	if cfg.LogFailures || cfg.IncludeCurrency || cfg.Service != "ipdata" || cfg.Cache != geoip.CacheSome || !cfg.TrustHeaders {
		t.Errorf("got %+v", cfg)
	}
	if strings.Join(cfg.CacheTags, "|") != "geo|places" || cfg.CacheExpires != 10*time.Minute || cfg.CacheStore != "memory" {
		t.Errorf("cache settings = %v %v %q", cfg.CacheTags, cfg.CacheExpires, cfg.CacheStore)
	}
	s := cfg.Services
	if s.MaxMindDatabase.DatabasePath != "/srv/geo.mmdb" || s.MaxMindDatabase.LicenseKey != "license" || strings.Join(s.MaxMindDatabase.Locales, ",") != "de,en" {
		t.Errorf("MaxMindDatabase = %+v", s.MaxMindDatabase)
	}
	if s.MaxMindAPI.UserID != "42" || s.MaxMindAPI.LicenseKey != "license" {
		t.Errorf("MaxMindAPI = %+v", s.MaxMindAPI)
	}
	if s.IPData.Key != "ipdata-key" || s.IPGeoLocation.Key != "ipgeo-key" || s.IPFinder.Key != "ipfinder-key" || s.IPApi.Key != "ipapi-key" {
		t.Errorf("keys = %+v", s)
	}
}

func TestAnUnknownServiceStopsTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"GEOIP_SERVICE": "nope"}),
		Packages: []laravel.Package{geoip.New()},
	})
	if err == nil || !strings.Contains(err.Error(), `GEOIP_SERVICE is "nope"`) {
		t.Fatalf("got %v", err)
	}
}

func TestAnInvalidCacheModeStopsTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"GEOIP_CACHE": "sometimes"}),
		Packages: []laravel.Package{geoip.New()},
	})
	if err == nil || !strings.Contains(err.Error(), "GEOIP_CACHE") {
		t.Fatalf("got %v", err)
	}
}

func TestANonPositiveExpiryWhileCachingStopsTheApplication(t *testing.T) {
	_, err := laravel.New(laravel.Options{
		Config:   laraveltest.Config(),
		Env:      config.NewEnv(map[string]string{"GEOIP_CACHE_EXPIRES": "0"}),
		Packages: []laravel.Package{geoip.New()},
	})
	if err == nil || !strings.Contains(err.Error(), "GEOIP_CACHE_EXPIRES") {
		t.Fatalf("got %v", err)
	}
}

func TestLookupsFailWithoutAService(t *testing.T) {
	client, g := newApp(t, nil)

	if _, err := g.Location(client.Context(), "81.2.69.142"); !errors.Is(err, geoip.ErrNoService) {
		t.Fatalf("got %v, want ErrNoService", err)
	}
	client.Get("/where?ip=81.2.69.142").AssertStatus(500)
}

func TestAServiceLocatesPublicAddressesAndAddsTheCurrency(t *testing.T) {
	service := &countingService{}
	client, _ := newApp(t, withService(service))

	location, err := geoip.Locate(client.Context(), "8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	if location.IP != "8.8.8.8" || location.City != "Columbus" || location.Currency != "USD" || location.Default || location.Cached {
		t.Errorf("got %+v", location)
	}
}

func TestTheCurrencyIsLeftOutWhenTurnedOff(t *testing.T) {
	client, g := newApp(t, withService(&countingService{}, func(cfg *geoip.Config) { cfg.IncludeCurrency = false }))

	location, err := g.Location(client.Context(), "8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	if location.Currency != "" || g.Currency("US") != "" {
		t.Errorf("Currency = %q", location.Currency)
	}
}

func TestCurrencyMapsCountriesToCurrencies(t *testing.T) {
	_, g := newApp(t, nil)

	for iso, want := range map[string]string{"US": "USD", "GB": "GBP", "DE": "EUR", "JP": "JPY", "SE": "SEK", "XX": ""} {
		if got := g.Currency(iso); got != want {
			t.Errorf("Currency(%q) = %q, want %q", iso, got, want)
		}
	}
}

func TestAServicesOwnCurrencyIsKept(t *testing.T) {
	service := geoipFunc(func(ip string) (*geoip.Location, error) {
		return &geoip.Location{IP: ip, ISOCode: "US", Currency: "XYZ"}, nil
	})
	client, g := newApp(t, withService(service))

	location, _ := g.Location(client.Context(), "8.8.8.8")
	if location.Currency != "XYZ" {
		t.Errorf("Currency = %q", location.Currency)
	}
}

type geoipFunc func(ip string) (*geoip.Location, error)

func (f geoipFunc) Locate(_ context.Context, ip string) (*geoip.Location, error) { return f(ip) }

func TestPrivateAndReservedAddressesGetTheDefaultLocation(t *testing.T) {
	service := &countingService{}
	client, g := newApp(t, withService(service))

	for _, ip := range []string{"127.0.0.1", "10.1.2.3", "192.168.1.1", "172.16.0.1", "169.254.1.1", "0.1.2.3", "::1", "fd00::1", "not an ip"} {
		location, err := g.Location(client.Context(), ip)
		if err != nil {
			t.Fatal(err)
		}
		if !location.Default || location.City != "New Haven" || location.IP != "127.0.0.0" {
			t.Errorf("%s: got %+v", ip, location)
		}
	}
	if n := service.calls.Load(); n != 0 {
		t.Errorf("the service was asked %d times", n)
	}
}

func TestAFailedLookupGetsTheDefaultLocation(t *testing.T) {
	service := &countingService{err: errors.New("the service is down")}
	client, g := newApp(t, withService(service))

	location, err := g.Location(client.Context(), "8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	if !location.Default || location.State != "CT" {
		t.Errorf("got %+v", location)
	}
	// Defaults aren't cached, so the next lookup asks again.
	g.Location(client.Context(), "8.8.8.8")
	if n := service.calls.Load(); n != 2 {
		t.Errorf("the service was asked %d times, want 2", n)
	}
}

func TestTheDefaultLocationCanBeChanged(t *testing.T) {
	client, g := newApp(t, withService(&countingService{}, func(cfg *geoip.Config) {
		cfg.DefaultLocation.City = "Chicago"
		cfg.DefaultLocation.State = "IL"
	}))

	location, _ := g.Location(client.Context(), "10.0.0.1")
	if location.City != "Chicago" || location.State != "IL" || location.Country != "United States" || !location.Default {
		t.Errorf("got %+v", location)
	}
}

func TestACancelledLookupReturnsTheContextsError(t *testing.T) {
	service := geoipFunc(func(string) (*geoip.Location, error) { return nil, context.Canceled })
	client, g := newApp(t, withService(service))
	ctx, cancel := context.WithCancel(client.Context())
	cancel()

	if _, err := g.Location(ctx, "8.8.8.8"); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestLocationsAreCached(t *testing.T) {
	service := &countingService{}
	client, g := newApp(t, withService(service))
	ctx := client.Context()

	first, _ := g.Location(ctx, "8.8.8.8")
	second, _ := g.Location(ctx, "8.8.8.8")

	if first.Cached || !second.Cached || second.City != "Columbus" || second.Currency != "USD" {
		t.Errorf("first %+v, second %+v", first, second)
	}
	if n := service.calls.Load(); n != 1 {
		t.Errorf("the service was asked %d times, want 1", n)
	}
	cached, ok, err := g.Cache().Get(ctx, "8.8.8.8")
	if err != nil || !ok || cached.City != "Columbus" {
		t.Errorf("Cache().Get = %+v, %v, %v", cached, ok, err)
	}
}

func TestCachedLocationsExpire(t *testing.T) {
	service := &countingService{}
	client, g := newApp(t, withService(service))
	ctx := client.Context()

	g.Location(ctx, "8.8.8.8")
	client.Travel(31 * time.Second)
	location, _ := g.Location(ctx, "8.8.8.8")

	if location.Cached || service.calls.Load() != 2 {
		t.Errorf("got %+v after %d calls", location, service.calls.Load())
	}
}

func TestCachingCanBeTurnedOff(t *testing.T) {
	service := &countingService{}
	client, g := newApp(t, withService(service), laraveltest.Env(map[string]string{"GEOIP_CACHE": "none"}))

	g.Location(client.Context(), "8.8.8.8")
	location, _ := g.Location(client.Context(), "8.8.8.8")

	if location.Cached || service.calls.Load() != 2 {
		t.Errorf("got %+v after %d calls", location, service.calls.Load())
	}
}

func TestSomeCachesOnlyTheClientsOwnLocation(t *testing.T) {
	service := &countingService{}
	client, _ := newApp(t, withService(service), laraveltest.Env(map[string]string{"GEOIP_CACHE": "some"}))

	// An address asked for isn't cached...
	client.Get("/where?ip=8.8.8.8").AssertOK().AssertJSONPath("cached", false)
	client.Get("/where?ip=8.8.8.8").AssertOK().AssertJSONPath("cached", false)
	// ...but the client's own is.
	visitor := client.WithIP("8.8.4.4")
	visitor.Get("/where").AssertOK().AssertJSONPath("ip", "8.8.4.4").AssertJSONPath("cached", false)
	visitor.Get("/where").AssertOK().AssertJSONPath("cached", true)

	if n := service.calls.Load(); n != 3 {
		t.Errorf("the service was asked %d times, want 3", n)
	}
}

func TestTheClearCommandForgetsCachedLocations(t *testing.T) {
	service := &countingService{}
	client, g := newApp(t, withService(service))
	ctx := client.Context()

	g.Location(ctx, "8.8.8.8")
	client.Command("geoip:clear").AssertSuccessful().AssertErrorOutputContains("complete")
	location, _ := g.Location(ctx, "8.8.8.8")

	if location.Cached || service.calls.Load() != 2 {
		t.Errorf("got %+v after %d calls", location, service.calls.Load())
	}
}

func TestClearingLeavesTheRestOfTheCache(t *testing.T) {
	client, g := newApp(t, withService(&countingService{}))
	ctx := client.Context()
	if err := cache.Put(ctx, "unrelated", "kept", time.Hour); err != nil {
		t.Fatal(err)
	}

	g.Location(ctx, "8.8.8.8")
	if err := g.Cache().Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := g.Cache().Get(ctx, "8.8.8.8"); ok {
		t.Error("the location is still cached")
	}
	if value, ok, _ := cache.Get[string](ctx, "unrelated"); !ok || value != "kept" {
		t.Errorf("the rest of the cache is gone: %q, %v", value, ok)
	}
}

func TestTheClearCommandRefusesWithoutTags(t *testing.T) {
	client, g := newApp(t, withService(&countingService{}, func(cfg *geoip.Config) { cfg.CacheTags = nil }))

	client.Command("geoip:clear").AssertFailed().AssertErrorOutputContains("no tags")
	if err := g.Cache().Flush(client.Context()); !errors.Is(err, geoip.ErrNoCacheTags) {
		t.Errorf("Flush = %v", err)
	}
	// Without tags, locations are cached under their address.
	g.Location(client.Context(), "8.8.8.8")
	if _, ok, _ := g.Cache().Get(client.Context(), "8.8.8.8"); !ok {
		t.Error("the location wasn't cached")
	}
}

func TestTheUpdateCommandSaysWhenAServiceCantUpdate(t *testing.T) {
	client, _ := newApp(t, withService(&countingService{}))

	client.Command("geoip:update").AssertSuccessful().AssertErrorOutputContains(`"counting" does not support updating`)
}

func TestTheUpdateCommandFailsWithoutAService(t *testing.T) {
	client, _ := newApp(t, nil)

	client.Command("geoip:update").AssertFailed().AssertErrorOutputContains("GEOIP_SERVICE")
}

func TestTheRequestsClientIsLocatedWhenNoAddressIsGiven(t *testing.T) {
	service := &countingService{}
	client, _ := newApp(t, withService(service))

	client.WithIP("8.8.8.8").Get("/where").AssertOK().
		AssertJSONPath("ip", "8.8.8.8").
		AssertJSONPath("city", "Columbus").
		AssertJSONPath("default", false)
}

func TestALocalClientGetsTheDefaultLocation(t *testing.T) {
	client, _ := newApp(t, withService(&countingService{}))

	client.WithIP("127.0.0.1").Get("/where").AssertOK().
		AssertJSONPath("ip", "127.0.0.0").
		AssertJSONPath("default", true).
		AssertJSONPath("city", "New Haven")
}

func TestTheDefaultLocationCarriesTheClientsAddress(t *testing.T) {
	service := &countingService{err: errors.New("down")}
	client, _ := newApp(t, withService(service))

	client.WithIP("8.8.4.4").Get("/where?ip=10.0.0.1").AssertOK().
		AssertJSONPath("ip", "8.8.4.4").
		AssertJSONPath("default", true)
}

func TestForwardingHeadersAreIgnoredByDefault(t *testing.T) {
	client, _ := newApp(t, nil)

	client.WithIP("8.8.4.4").WithHeader("X-Forwarded-For", "1.1.1.1").
		Get("/client-ip").AssertOK().AssertSee("8.8.4.4")
	client.WithIP("10.0.0.2").WithHeader("X-Real-IP", "1.1.1.1").
		Get("/client-ip").AssertOK().AssertSee("127.0.0.0")
}

func TestTrustedHeadersAreReadInTorannGeoIPsOrder(t *testing.T) {
	client, _ := newApp(t, nil, laraveltest.Env(map[string]string{"GEOIP_TRUST_HEADERS": "true"}))
	local := client.WithIP("10.0.0.2")

	local.WithHeader("X-Real-IP", "10.0.0.3, 203.0.113.9, 1.1.1.1").
		Get("/client-ip").AssertOK().AssertSee("203.0.113.9")
	local.WithHeader("X-Real-IP", "1.0.0.1").WithHeader("Client-IP", "9.9.9.9").
		Get("/client-ip").AssertOK().AssertSee("9.9.9.9")
	local.WithHeader("X-Forwarded", `for="[2001:480::1]:4711";proto=https`).
		Get("/client-ip").AssertOK().AssertSee("2001:480::1")
	// Laravel drops X-Forwarded-For and Forwarded from peers that aren't
	// trusted proxies, before the package sees them.
	local.WithHeader("X-Forwarded-For", "1.1.1.1").
		Get("/client-ip").AssertOK().AssertSee("127.0.0.0")
	local.WithHeader("X-Cluster-Client-IP", "8.8.8.8").
		Get("/client-ip").AssertOK().AssertSee("8.8.8.8")
	// The connection's address comes before the last two headers.
	client.WithIP("8.8.4.4").WithHeader("X-Cluster-Client-IP", "8.8.8.8").
		Get("/client-ip").AssertOK().AssertSee("8.8.4.4")
	local.WithHeader("X-Real-IP", "192.168.0.1").
		Get("/client-ip").AssertOK().AssertSee("127.0.0.0")
}

func TestATrustedProxysForwardedForIsBelieved(t *testing.T) {
	trustProxies := laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		options.Middleware = func(m *laravel.Middleware, _ *config.Config) {
			m.Proxies = []string{"10.0.0.0/8"}
		}
	})
	client, _ := newApp(t, nil, trustProxies)

	client.WithIP("10.0.0.2").WithHeader("X-Forwarded-For", "203.0.113.9").
		Get("/client-ip").AssertOK().AssertSee("203.0.113.9")
}

func TestLocationsOutsideARequestUseTheFallbackAddress(t *testing.T) {
	client, g := newApp(t, withService(&countingService{}))

	location, _ := g.Location(client.Context(), "")
	if !location.Default || location.IP != "127.0.0.0" {
		t.Errorf("got %+v", location)
	}
	if got := g.ClientIP(nil); got != "127.0.0.0" {
		t.Errorf("ClientIP(nil) = %q", got)
	}
}

func TestPublic(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8":         true,
		"81.2.69.142":     true,
		"2001:480::1":     true,
		"::ffff:8.8.8.8":  true,
		"100.64.0.1":      true,
		"127.0.0.1":       false,
		"10.0.0.1":        false,
		"172.31.255.255":  false,
		"172.32.0.1":      true,
		"192.168.10.1":    false,
		"169.254.0.1":     false,
		"0.0.0.0":         false,
		"255.255.255.255": false,
		"::1":             false,
		"::":              false,
		"fc00::1":         false,
		"fe80::1":         false,
		"fe80::1%en0":     false,
		"":                false,
		"8.8.8":           false,
		"example.com":     false,
	} {
		if got := geoip.Public(ip); got != want {
			t.Errorf("Public(%q) = %v, want %v", ip, got, want)
		}
	}
}

func TestLocationHelpers(t *testing.T) {
	location := &geoip.Location{IP: "8.8.8.8", City: "Columbus", State: "OH", Extra: map[string]any{"isp": "Example", "city": "ignored"}}

	if got := location.DisplayName(); got != "Columbus, OH" {
		t.Errorf("DisplayName = %q", got)
	}
	if got := (&geoip.Location{State: "OH"}).DisplayName(); got != "OH" {
		t.Errorf("DisplayName without a city = %q", got)
	}
	if !location.Same("8.8.8.8") || location.Same("8.8.4.4") {
		t.Error("Same is wrong")
	}
	m := location.ToMap()
	if m["city"] != "Columbus" || m["isp"] != "Example" || m["default"] != false || m["iso_code"] != "" {
		t.Errorf("ToMap = %v", m)
	}
	clone := location.Clone()
	clone.Extra["isp"] = "Changed"
	if location.Extra["isp"] != "Example" {
		t.Error("Clone shares Extra")
	}
}

func TestTheServiceIsSafeForConcurrentLookups(t *testing.T) {
	service := &countingService{}
	client, g := newApp(t, withService(service))
	ctx := client.Context()

	done := make(chan struct{})
	for range 8 {
		go func() {
			defer func() { done <- struct{}{} }()
			for range 20 {
				if _, err := g.Location(ctx, "8.8.8.8"); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	for range 8 {
		<-done
	}
}
