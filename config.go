package geoip

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"go.laravel.com/config"
)

// CacheMode is which locations are cached: torann/geoip's cache setting.
type CacheMode string

const (
	// CacheAll caches every location found.
	CacheAll CacheMode = "all"
	// CacheSome caches only the requesting client's location, looked up
	// without an address.
	CacheSome CacheMode = "some"
	// CacheNone caches nothing.
	CacheNone CacheMode = "none"
)

// The names of the built-in services, which GEOIP_SERVICE selects.
const (
	MaxMindDatabaseService = "maxmind_database"
	MaxMindAPIService      = "maxmind_api"
	IPApiService           = "ipapi"
	IPGeoLocationService   = "ipgeolocation"
	IPDataService          = "ipdata"
	IPFinderService        = "ipfinder"
)

// Config is the package's settings, torann/geoip's config/geoip.php.
// Register reads them from the environment, then hands them to each function
// given to [New]:
//
//	geoip.New(func(cfg *geoip.Config) {
//		cfg.DefaultLocation.City = "Chicago"
//		cfg.Services.Custom["mine"] = MyService{}
//	})
type Config struct {
	// LogFailures logs lookups that fail. GEOIP_LOG_FAILURES sets it, and
	// it's on unless set.
	LogFailures bool
	// IncludeCurrency fills in a location's currency from its country when
	// the service didn't. GEOIP_INCLUDE_CURRENCY sets it, and it's on
	// unless set.
	IncludeCurrency bool
	// Service names the service that looks addresses up: one of the
	// built-in names, such as maxmind_database, or a key of
	// Services.Custom. GEOIP_SERVICE sets it. Lookups fail with
	// [ErrNoService] while it's empty.
	Service string
	// Services are each service's settings.
	Services Services

	// Cache is which locations are cached. GEOIP_CACHE sets it: all (the
	// default), some or none.
	Cache CacheMode
	// CacheTags group the cached locations, so geoip:clear can clear them
	// alone. GEOIP_CACHE_TAGS sets them, separated by commas:
	// torann-geoip-location unless set.
	CacheTags []string
	// CacheExpires is how long a location stays cached. GEOIP_CACHE_EXPIRES
	// sets it in seconds, 30 unless set.
	CacheExpires time.Duration
	// CacheStore names the cache store, such as redis. GEOIP_CACHE_STORE
	// sets it, and CACHE_STORE's store is used while it's empty.
	CacheStore string

	// DefaultLocation is returned when an address can't be located. Its IP
	// is replaced by the client's address, as in torann/geoip.
	DefaultLocation Location

	// TrustHeaders makes [GeoIP.ClientIP] read the forwarding headers
	// torann/geoip reads, from any client. GEOIP_TRUST_HEADERS sets it, and
	// it's off unless set, so the client's address is r.IP(), which honors
	// the application's trusted proxies.
	TrustHeaders bool
}

// Services are the settings of the built-in services, and the application's
// own services.
type Services struct {
	MaxMindDatabase MaxMindDatabaseConfig
	MaxMindAPI      MaxMindAPIConfig
	IPApi           IPApiConfig
	IPGeoLocation   IPGeoLocationConfig
	IPData          IPDataConfig
	IPFinder        IPFinderConfig
	// Custom are the application's own services by name, which
	// GEOIP_SERVICE may select. A custom service named like a built-in
	// one replaces it.
	Custom map[string]Service
}

// MaxMindDatabaseConfig is the maxmind_database service's settings.
type MaxMindDatabaseConfig struct {
	// DatabasePath is the GeoIP2 or GeoLite2 City database.
	// GEOIP_DATABASE_PATH sets it: storage/app/geoip.mmdb unless set.
	DatabasePath string
	// LicenseKey is the MaxMind license key geoip:update downloads with.
	// MAXMIND_LICENSE_KEY sets it.
	LicenseKey string
	// UpdateURL is what geoip:update downloads, a .tar.gz holding a .mmdb
	// file. GEOIP_UPDATE_URL sets it; while it's empty, it's the GeoLite2
	// City download for LicenseKey.
	UpdateURL string
	// Locales are the languages of the names, in order of preference.
	// GEOIP_LOCALES sets them: en unless set.
	Locales []string
}

// MaxMindAPIConfig is the maxmind_api service's settings, for MaxMind's
// GeoIP2 City web service.
type MaxMindAPIConfig struct {
	// UserID is the MaxMind account ID. MAXMIND_USER_ID sets it.
	UserID string
	// LicenseKey is MAXMIND_LICENSE_KEY.
	LicenseKey string
	// Locales are the languages of the names, in order of preference.
	// GEOIP_LOCALES sets them: en unless set.
	Locales []string
	// Host is the web service's host, geoip.maxmind.com unless changed.
	// MAXMIND_HOST sets it; geolite.info is GeoLite2's.
	Host string
	// Endpoint replaces https://Host/geoip/v2.1/city/, such as for tests.
	Endpoint string
}

// IPApiConfig is the ipapi service's settings, for ip-api.com.
type IPApiConfig struct {
	// Key is an ip-api Pro key, which moves requests to pro.ip-api.com.
	// IPAPI_KEY sets it.
	Key string
	// Secure uses HTTPS for Pro requests. IPAPI_SECURE sets it, and it's on
	// unless set. The free service only answers over HTTP.
	Secure bool
	// Lang is the language of the names. IPAPI_LANG sets it: en unless set.
	Lang string
	// ContinentPath is the JSON file mapping country codes to continents,
	// which geoip:update writes. Its default is storage/app/continents.json.
	ContinentPath string
	// ContinentURL is the CSV of country codes and continents geoip:update
	// downloads.
	ContinentURL string
	// Endpoint replaces the service's base URL, such as for tests.
	Endpoint string
}

// IPGeoLocationConfig is the ipgeolocation service's settings, for
// ipgeolocation.io.
type IPGeoLocationConfig struct {
	// Key is IPGEOLOCATION_KEY.
	Key string
	// Lang is the language of the names. IPGEOLOCATION_LANG sets it: en
	// unless set.
	Lang string
	// Endpoint replaces https://api.ipgeolocation.io/, such as for tests.
	Endpoint string
}

// IPDataConfig is the ipdata service's settings, for ipdata.co.
type IPDataConfig struct {
	// Key is IPDATA_API_KEY.
	Key string
	// Endpoint replaces https://api.ipdata.co/, such as for tests.
	Endpoint string
}

// IPFinderConfig is the ipfinder service's settings, for ipfinder.io.
type IPFinderConfig struct {
	// Key is IPFINDER_API_KEY.
	Key string
	// Endpoint replaces https://api.ipfinder.io/v1/, such as for tests.
	Endpoint string
}

// configFromEnv reads the settings, with storage as the application's
// storage directory.
func configFromEnv(env *config.Env, storage string) Config {
	locales := env.List("GEOIP_LOCALES")
	if len(locales) == 0 {
		locales = []string{"en"}
	}
	tags := []string{"torann-geoip-location"}
	if _, ok := env.Lookup("GEOIP_CACHE_TAGS"); ok {
		tags = env.List("GEOIP_CACHE_TAGS")
	}
	licenseKey := env.String("MAXMIND_LICENSE_KEY", "")

	return Config{
		LogFailures:     env.Bool("GEOIP_LOG_FAILURES", true),
		IncludeCurrency: env.Bool("GEOIP_INCLUDE_CURRENCY", true),
		Service:         env.String("GEOIP_SERVICE", ""),
		Services: Services{
			MaxMindDatabase: MaxMindDatabaseConfig{
				DatabasePath: env.String("GEOIP_DATABASE_PATH", filepath.Join(storage, "app", "geoip.mmdb")),
				LicenseKey:   licenseKey,
				UpdateURL:    env.String("GEOIP_UPDATE_URL", ""),
				Locales:      locales,
			},
			MaxMindAPI: MaxMindAPIConfig{
				UserID:     env.String("MAXMIND_USER_ID", ""),
				LicenseKey: licenseKey,
				Locales:    locales,
				Host:       env.String("MAXMIND_HOST", "geoip.maxmind.com"),
			},
			IPApi: IPApiConfig{
				Key:           env.String("IPAPI_KEY", ""),
				Secure:        env.Bool("IPAPI_SECURE", true),
				Lang:          env.String("IPAPI_LANG", "en"),
				ContinentPath: filepath.Join(storage, "app", "continents.json"),
				ContinentURL:  "https://dev.maxmind.com/static/csv/codes/country_continent.csv",
			},
			IPGeoLocation: IPGeoLocationConfig{
				Key:  env.String("IPGEOLOCATION_KEY", ""),
				Lang: env.String("IPGEOLOCATION_LANG", "en"),
			},
			IPData:   IPDataConfig{Key: env.String("IPDATA_API_KEY", "")},
			IPFinder: IPFinderConfig{Key: env.String("IPFINDER_API_KEY", "")},
			Custom:   map[string]Service{},
		},
		Cache: env.Value("GEOIP_CACHE", CacheAll, func(value string) (CacheMode, error) {
			switch mode := CacheMode(strings.ToLower(value)); mode {
			case CacheAll, CacheSome, CacheNone:
				return mode, nil
			}

			return "", errors.New("isn't all, some or none")
		}),
		CacheTags:       tags,
		CacheExpires:    time.Duration(env.Int("GEOIP_CACHE_EXPIRES", 30)) * time.Second,
		CacheStore:      env.String("GEOIP_CACHE_STORE", ""),
		DefaultLocation: DefaultLocation(),
		TrustHeaders:    env.Bool("GEOIP_TRUST_HEADERS", false),
	}
}
