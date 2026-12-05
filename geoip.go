// Package geoip finds where visitors are, and their currency, from their IP
// addresses, after torann/geoip (GeoIP for Laravel). It looks addresses up
// in a MaxMind database or one of several web services, caches what it
// finds, and returns a default location for addresses it can't locate.
//
// Install it in bootstrap/app.go and choose a service with GEOIP_SERVICE:
//
//	Packages: []laravel.Package{geoip.New()},
//
// Then locate the request's client, or any address:
//
//	location, err := geoip.Locate(r, "")
//	location, err := geoip.Locate(r, "81.2.69.142")
package geoip

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"

	laravel "go.laravel.com"
	"go.laravel.com/web"
)

// GeoIP is the package and its service: torann/geoip's GeoIP class.
type GeoIP struct {
	configure []func(cfg *Config)

	config Config
	cache  *Cache

	mu       sync.RWMutex
	services map[string]Service
	swapped  Service
}

// New returns the package. Each configure function changes the settings
// read from the environment.
func New(configure ...func(cfg *Config)) *GeoIP {
	return &GeoIP{configure: configure}
}

// From returns the GeoIP that ctx's application installed.
func From(ctx context.Context) *GeoIP {
	return laravel.ServicesOf[*GeoIP](ctx)
}

// Locate returns the location of ip, or of the request's client when ip is
// empty and ctx is the request, using the GeoIP that ctx's application
// installed. It's torann/geoip's geoip($ip) helper:
//
//	location, err := geoip.Locate(r, "")
func Locate(ctx context.Context, ip string) (*Location, error) {
	return From(ctx).Location(ctx, ip)
}

// Register installs the package: its service, and the geoip:update and
// geoip:clear commands. It refuses to start when GEOIP_SERVICE names no
// service.
func (g *GeoIP) Register(app *laravel.Registrar) error {
	cfg := configFromEnv(app.Env(), app.Config().App.StoragePath())
	for _, change := range g.configure {
		change(&cfg)
	}

	services := cfg.Services.builtIn()
	maps.Copy(services, cfg.Services.Custom)
	if cfg.Service != "" && services[cfg.Service] == nil {
		names := slices.Sorted(maps.Keys(services))

		return fmt.Errorf("geoip: GEOIP_SERVICE is %q, which isn't one of %v", cfg.Service, names)
	}
	if cfg.Cache != CacheNone && cfg.CacheExpires <= 0 {
		return errors.New("geoip: GEOIP_CACHE_EXPIRES must be positive while caching is on: set GEOIP_CACHE=none to turn caching off")
	}

	g.mu.Lock()
	g.config = cfg
	g.services = services
	g.swapped = nil
	g.mu.Unlock()
	g.cache = &Cache{
		store:   cfg.CacheStore,
		tags:    slices.Clone(cfg.CacheTags),
		expires: cfg.CacheExpires,
	}

	app.Services(g)
	app.Commands(&Update{geoip: g}, &Clear{geoip: g})

	return nil
}

// Config returns the settings.
func (g *GeoIP) Config() *Config {
	return &g.config
}

// Cache returns the cache of located addresses.
func (g *GeoIP) Cache() *Cache {
	return g.cache
}

// Service returns the service GEOIP_SERVICE selects, or [ErrNoService].
func (g *GeoIP) Service() (Service, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.swapped != nil {
		return g.swapped, nil
	}
	if service := g.services[g.config.Service]; service != nil {
		return service, nil
	}

	return nil, ErrNoService
}

// Swap makes lookups use service in place of the configured one until the
// returned function is called, such as a test's fake. geoiptest.New uses
// it.
func (g *GeoIP) Swap(service Service) (restore func()) {
	g.mu.Lock()
	previous := g.swapped
	g.swapped = service
	g.mu.Unlock()

	return func() {
		g.mu.Lock()
		g.swapped = previous
		g.mu.Unlock()
	}
}

// Currency returns the currency of the country with the ISO code iso, such
// as USD for US, or "" when GEOIP_INCLUDE_CURRENCY is off or the country is
// unknown.
func (g *GeoIP) Currency(iso string) string {
	if !g.config.IncludeCurrency {
		return ""
	}

	return currencies[iso]
}

// Location returns the location of ip, or of the request's client when ip
// is empty and ctx is the request (a *web.Request). It's torann/geoip's
// getLocation:
//
//   - a cached location is returned with Cached set;
//   - a public address is looked up with the service, and its currency is
//     filled in from its country when the service gave none;
//   - a private or reserved address, or one the service fails to locate,
//     gets the default location, with Default set and the client's address
//     as its IP. Failures are logged while GEOIP_LOG_FAILURES is on.
//
// Locations the service found are cached as GEOIP_CACHE says. Location
// returns [ErrNoService] while no service is configured, and ctx's error
// when it ends during the lookup. Cache failures are logged, not returned,
// so a cache outage doesn't stop lookups.
func (g *GeoIP) Location(ctx context.Context, ip string) (*Location, error) {
	clientIP := fallbackIP
	if r, ok := ctx.(*web.Request); ok {
		clientIP = g.ClientIP(r)
	}
	asked := ip
	if ip == "" {
		ip = clientIP
	}

	location, err := g.find(ctx, ip, clientIP)
	if err != nil {
		return nil, err
	}
	if g.shouldCache(location, asked) {
		if err := g.cache.Set(ctx, ip, location); err != nil {
			slog.WarnContext(ctx, "geoip: caching the location failed", "ip", ip, "error", err)
		}
	}

	return location, nil
}

// find returns the location of ip from the cache, the service, or the
// default location.
func (g *GeoIP) find(ctx context.Context, ip, clientIP string) (*Location, error) {
	if g.config.Cache != CacheNone {
		location, ok, err := g.cache.Get(ctx, ip)
		if err != nil {
			slog.WarnContext(ctx, "geoip: reading the cache failed", "ip", ip, "error", err)
		}
		if ok {
			location.Cached = true

			return location, nil
		}
	}

	service, err := g.Service()
	if err != nil {
		return nil, err
	}
	if Public(ip) {
		location, err := service.Locate(ctx, ip)
		if err == nil && location != nil {
			location = location.Clone()
			if location.Currency == "" {
				location.Currency = g.Currency(location.ISOCode)
			}
			location.Default = false
			location.Cached = false

			return location, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil {
			err = ErrAddressNotFound
		}
		if g.config.LogFailures {
			slog.ErrorContext(ctx, "geoip: locating the address failed", "ip", ip, "service", g.config.Service, "error", err)
		}
	}

	location := g.config.DefaultLocation.Clone()
	location.IP = clientIP
	location.Default = true
	location.Cached = false

	return location, nil
}

// shouldCache reports whether to cache location, found for the address
// asked for, which is empty for the client's own.
func (g *GeoIP) shouldCache(location *Location, asked string) bool {
	if location.Default || location.Cached {
		return false
	}
	switch g.config.Cache {
	case CacheAll:
		return true
	case CacheSome:
		return asked == ""
	}

	return false
}

var _ laravel.Package = (*GeoIP)(nil)
