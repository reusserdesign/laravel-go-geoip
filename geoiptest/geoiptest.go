// Package geoiptest replaces an application's GeoIP service with a [Fake]
// that answers with the locations a test gives it and records each lookup,
// so tests never open a database or call a web service:
//
//	func TestShowsTheVisitorsCountry(t *testing.T) {
//		client := laraveltest.New(t, bootstrap.Options())
//		fake := geoiptest.New(t, client).
//			Respond("81.2.69.142", geoip.Location{ISOCode: "GB", Country: "United Kingdom"})
//
//		client.WithIP("81.2.69.142").Get("/").AssertOK().AssertSee("United Kingdom")
//
//		fake.AssertLookedUp("81.2.69.142")
//	}
//
// Lookups still go through the package, so the cache, the currency and the
// default location for private addresses behave as in production.
package geoiptest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	geoip "github.com/reusserdesign/laravel-go-geoip"
)

// ErrNotFaked is the error a [Fake] returns for an address it has no
// answer for, which makes the lookup return the default location.
var ErrNotFaked = errors.New("geoiptest: no location is faked for the address")

// Fake is a [geoip.Service] with scripted answers. It's safe for concurrent
// use.
type Fake struct {
	t testing.TB

	mu        sync.Mutex
	locations map[string]geoip.Location
	failures  map[string]error
	fallback  *geoip.Location
	lookups   []string
}

// New installs a Fake as the GeoIP service of the application client tests,
// until the test ends, and returns it.
func New(t testing.TB, client interface{ Context() context.Context }) *Fake {
	t.Helper()
	f := &Fake{t: t, locations: map[string]geoip.Location{}, failures: map[string]error{}}
	restore := geoip.From(client.Context()).Swap(f)
	t.Cleanup(restore)

	return f
}

// Respond makes lookups of ip answer location, with its IP set to ip when
// it's empty, and returns f for chaining.
func (f *Fake) Respond(ip string, location geoip.Location) *Fake {
	if location.IP == "" {
		location.IP = ip
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.locations[ip] = location
	delete(f.failures, ip)

	return f
}

// RespondToAll makes lookups of addresses without an answer of their own
// answer location, with its IP set to the address, and returns f.
func (f *Fake) RespondToAll(location geoip.Location) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fallback = &location

	return f
}

// Fail makes lookups of ip fail with err, as a service that's down does,
// and returns f.
func (f *Fake) Fail(ip string, err error) *Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[ip] = err
	delete(f.locations, ip)

	return f
}

// Locate answers a lookup and records it.
func (f *Fake) Locate(_ context.Context, ip string) (*geoip.Location, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lookups = append(f.lookups, ip)
	if err, ok := f.failures[ip]; ok {
		return nil, err
	}
	location, ok := f.locations[ip]
	if !ok {
		if f.fallback == nil {
			return nil, fmt.Errorf("%w: %s", ErrNotFaked, ip)
		}
		location = *f.fallback
		location.IP = ip
	}

	return location.Clone(), nil
}

// Lookups returns the addresses the service was asked for, in order.
func (f *Fake) Lookups() []string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return slices.Clone(f.lookups)
}

// AssertLookedUp fails the test unless the service was asked for ip.
func (f *Fake) AssertLookedUp(ip string) {
	f.t.Helper()
	if lookups := f.Lookups(); !slices.Contains(lookups, ip) {
		f.t.Errorf("geoiptest: expected %s to be looked up, but it wasn't. Looked up: %v", ip, lookups)
	}
}

// AssertNotLookedUp fails the test if the service was asked for ip.
func (f *Fake) AssertNotLookedUp(ip string) {
	f.t.Helper()
	if lookups := f.Lookups(); slices.Contains(lookups, ip) {
		f.t.Errorf("geoiptest: expected %s not to be looked up, but it was. Looked up: %v", ip, lookups)
	}
}

// AssertLookupCount fails the test unless the service was asked count
// times. Locations served from the cache, and private addresses, aren't
// asked for.
func (f *Fake) AssertLookupCount(count int) {
	f.t.Helper()
	if lookups := f.Lookups(); len(lookups) != count {
		f.t.Errorf("geoiptest: expected %d lookups, but there were %d: %v", count, len(lookups), lookups)
	}
}

// AssertNothingLookedUp fails the test if the service was asked anything.
func (f *Fake) AssertNothingLookedUp() {
	f.t.Helper()
	f.AssertLookupCount(0)
}

var _ geoip.Service = (*Fake)(nil)
