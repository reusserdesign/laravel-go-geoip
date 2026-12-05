# GeoIP for Laravel for Go

Find where your visitors are, and their currency, from their IP addresses in [Laravel for Go](https://go.laravel.com), after [torann/geoip](https://github.com/Torann/laravel-geoip) (GeoIP for Laravel). Look addresses up in a MaxMind GeoIP2 or GeoLite2 database, MaxMind's web service, ip-api, ipgeolocation, ipdata, ipfinder, or a service of your own. Locations are cached, and addresses that can't be located get a default location.

## Install

```shell
go get github.com/reusserdesign/laravel-go-geoip
```

In `bootstrap/app.go`, install the package:

```go
import geoip "github.com/reusserdesign/laravel-go-geoip"

Packages: []laravel.Package{
	geoip.New(),
},
```

Choose a service in `.env`. For a free GeoLite2 database, [sign up with MaxMind](https://www.maxmind.com/en/geolite2/signup), create a license key, then download the database:

```ini
GEOIP_SERVICE=maxmind_database
MAXMIND_LICENSE_KEY=your-license-key
```

```shell
laravel geoip:update
```

## Usage

`geoip.Locate` is torann/geoip's `geoip($ip)` helper. Pass the request and an empty address to locate the visitor, or any address:

```go
func Show(r *web.Request) *web.Response {
	location, err := geoip.Locate(r, "")
	if err != nil {
		return web.Fail(err)
	}

	return web.Text(location.Country + " " + location.Currency)
}

location, err := geoip.Locate(ctx, "81.2.69.142")
```

A `geoip.Location` has torann/geoip's attributes, and caches and encodes to JSON under the same names:

| Field | JSON | |
| --- | --- | --- |
| `IP` | `ip` | |
| `ISOCode` | `iso_code` | `US` |
| `Country` | `country` | `United States` |
| `City` | `city` | `New Haven` |
| `State` | `state` | `CT` |
| `StateName` | `state_name` | `Connecticut` |
| `PostalCode` | `postal_code` | `06510` |
| `Lat`, `Lon` | `lat`, `lon` | `41.31`, `-72.92` |
| `Timezone` | `timezone` | `America/New_York` |
| `Continent` | `continent` | `NA` |
| `Currency` | `currency` | `USD` |
| `Default` | `default` | The default location |
| `Cached` | `cached` | Read from the cache |
| `Localizations` | `localizations` | The MaxMind services' names in each locale |
| `Extra` | `extra` | The rest of ipgeolocation's and ipfinder's answers |

`location.DisplayName()` returns `City, State`, `location.Same(ip)` checks the address, and `location.ToMap()` returns the attributes by name.

A private or reserved address, such as `127.0.0.1` or `10.0.0.1`, and one the service fails to locate, get the default location, with `Default` set. Its `IP` is the visitor's address, as in torann/geoip. Failed lookups are logged while `GEOIP_LOG_FAILURES` is on.

`geoip.From(ctx)` returns the package's service, with `Location`, `ClientIP(r)`, `Currency(iso)`, `Service()` and `Cache()`.

### The visitor's address

`ClientIP(r)` is the visitor's public address, or `127.0.0.0` when it has none, as in local development. It's `r.IP()`, which believes `X-Forwarded-For` only from the proxies the application trusts in `m.Proxies`.

With `GEOIP_TRUST_HEADERS=true`, it reads the headers torann/geoip's `getClientIP` reads, in its order, and takes the first public address: `X-Forwarded-For`, `Client-IP`, `X-Real-IP`, `X-Forwarded`, `Forwarded-For`, `Forwarded`, the connection's address, `X-Forwarded-IP`, `X-Cluster-Client-IP`. Any client can send these, so only turn it on behind a proxy that replaces them. Laravel removes `X-Forwarded-For` and `Forwarded` from peers that aren't trusted proxies before the package sees them.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `GEOIP_SERVICE` | none | `maxmind_database`, `maxmind_api`, `ipapi`, `ipgeolocation`, `ipdata`, `ipfinder`, or a custom service's name. Lookups fail with `geoip.ErrNoService` while it's empty, and an unknown name stops the application from starting. |
| `GEOIP_LOG_FAILURES` | `true` | Log failed lookups |
| `GEOIP_INCLUDE_CURRENCY` | `true` | Fill in the currency from the country when the service gave none |
| `GEOIP_CACHE` | `all` | `all`, `some` (only the visitor's own location, looked up without an address) or `none` |
| `GEOIP_CACHE_TAGS` | `torann-geoip-location` | Comma-separated. `geoip:clear` clears what's cached under them. |
| `GEOIP_CACHE_EXPIRES` | `30` | Seconds |
| `GEOIP_CACHE_STORE` | `CACHE_STORE` | The cache store |
| `GEOIP_TRUST_HEADERS` | `false` | Read the visitor's address from forwarding headers, as above |
| `GEOIP_DATABASE_PATH` | `storage/app/geoip.mmdb` | `maxmind_database`'s database |
| `GEOIP_UPDATE_URL` | GeoLite2 City for `MAXMIND_LICENSE_KEY` | The `.tar.gz` `geoip:update` downloads |
| `GEOIP_LOCALES` | `en` | The MaxMind services' languages, in order of preference |
| `MAXMIND_LICENSE_KEY` | none | For `geoip:update` and `maxmind_api` |
| `MAXMIND_USER_ID` | none | `maxmind_api`'s account ID |
| `MAXMIND_HOST` | `geoip.maxmind.com` | `maxmind_api`'s host. `geolite.info` serves GeoLite2. |
| `IPAPI_KEY`, `IPAPI_SECURE`, `IPAPI_LANG` | none, `true`, `en` | ip-api Pro's key, which moves requests to `pro.ip-api.com`, over HTTPS unless `IPAPI_SECURE=false` |
| `IPGEOLOCATION_KEY`, `IPGEOLOCATION_LANG` | none, `en` | |
| `IPDATA_API_KEY` | none | |
| `IPFINDER_API_KEY` | none | |

Change anything else in code, such as the default location (torann/geoip's New Haven, Connecticut unless changed):

```go
geoip.New(func(cfg *geoip.Config) {
	cfg.DefaultLocation.City = "Chicago"
	cfg.DefaultLocation.State = "IL"
	cfg.DefaultLocation.StateName = "Illinois"
})
```

### Services of your own

Implement `geoip.Service` and add it under a name for `GEOIP_SERVICE` to select. It's only asked for public addresses, and an error gives the default location:

```go
type Lookup struct{}

func (Lookup) Locate(ctx context.Context, ip string) (*geoip.Location, error) {
	// ...
	return &geoip.Location{IP: ip, ISOCode: "CA", Country: "Canada"}, nil
}

geoip.New(func(cfg *geoip.Config) {
	cfg.Services.Custom["lookup"] = Lookup{}
})
```

A service that implements `geoip.Updater` too is updated by `geoip:update`.

## Commands

| Command | |
| --- | --- |
| `geoip:update` | Update the service's data. `maxmind_database` downloads the database and replaces it once it opens, and lookups use it right away. `ipapi` downloads its country-to-continent file to `storage/app/continents.json`. Other services say they don't support updating. |
| `geoip:clear` | Clear the cached locations, leaving the rest of the cache. It needs cache tags. |

## Testing an application

Package `geoiptest` replaces the service with a fake that answers with the locations you give it and records each lookup, so tests never open a database or call a service:

```go
import "github.com/reusserdesign/laravel-go-geoip/geoiptest"

fake := geoiptest.New(t, client).
	Respond("81.2.69.142", geoip.Location{ISOCode: "GB", Country: "United Kingdom"})

client.WithIP("81.2.69.142").Get("/").AssertOK().AssertSee("United Kingdom")

fake.AssertLookedUp("81.2.69.142")
```

`RespondToAll` answers every address, and `Fail` makes an address's lookup fail. Addresses without an answer get the default location. `AssertNotLookedUp`, `AssertLookupCount`, `AssertNothingLookedUp` and `Lookups` check what was asked. Lookups still go through the package, so caching, currencies and the default location for private addresses behave as in production.

## Differences from torann/geoip

- `geoip(null)` returns the GeoIP instance in PHP. Here `geoip.Locate(r, "")` locates the visitor, and `geoip.From(ctx)` returns the service.
- The visitor's address is `r.IP()`, which honors trusted proxies, unless `GEOIP_TRUST_HEADERS` turns on torann/geoip's header list.
- No test database is copied into place when the database file is missing. Lookups get the default location, and the error says to run `geoip:update`, which checks the download opens before replacing the file.
- Laravel for Go's cache has no tags, so the package namespaces its keys per tag the way Laravel's tagged cache does. That works on every store, where PHP's `geoip:clear` refuses the file and database stores. Without tags, `geoip:clear` refuses rather than flushing the whole cache.
- `GEOIP_CACHE_EXPIRES` is in seconds, as current Laravel reads torann/geoip's `cache_expires`. Cache failures are logged, not thrown.
- Failures are logged through the application's logger, not to `storage/logs/geoip.log`.
- ipgeolocation and ipfinder answers are mapped to the location's fields, rather than kept only under their own names, which left `iso_code` and the rest empty in PHP. Their whole answers are in `Extra`.
- ipapi asks for `continentCode` too, and falls back to the continent file `geoip:update` writes. It also reads `IPAPI_KEY`, which torann/geoip's config doesn't list.
- `maxmind_api` calls the GeoIP2 City web service directly rather than through MaxMind's PHP client, and a MaxMind `IP_ADDRESS_NOT_FOUND` answer gives the default location.
- IPv6 loopback, unspecified and link-local addresses get the default location, as private IPv6 addresses do.

## Testing this package

```shell
go test ./...
```

The web services are tested against `httptest` servers, and the MaxMind database against one the tests write with [mmdbwriter](https://github.com/maxmind/mmdbwriter), so no account or download is needed.
