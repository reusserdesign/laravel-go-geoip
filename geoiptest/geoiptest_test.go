package geoiptest_test

import (
	"errors"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	geoip "github.com/reusserdesign/laravel-go-geoip"
	"github.com/reusserdesign/laravel-go-geoip/geoiptest"
)

func newApp(t *testing.T, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{geoip.New()},
		Routes: laravel.Routes{
			Web: func(route *routing.Router, _ *config.Config) {
				route.Get("/country", func(r *web.Request) *web.Response {
					location, err := geoip.Locate(r, "")
					if err != nil {
						return web.Fail(err)
					}

					return web.Text(location.Country + " " + location.Currency)
				})
			},
		},
	}, with...)
}

// recorder is a testing.TB that records failures instead of failing.
type recorder struct {
	testing.TB
	failed bool
}

func (r *recorder) Errorf(string, ...any) { r.failed = true }
func (r *recorder) Helper()               {}

func TestAFakeAnswersLookupsWithoutAService(t *testing.T) {
	client := newApp(t)
	fake := geoiptest.New(t, client).
		Respond("81.2.69.142", geoip.Location{ISOCode: "GB", Country: "United Kingdom"})

	client.WithIP("81.2.69.142").Get("/country").AssertOK().AssertSee("United Kingdom GBP")

	fake.AssertLookedUp("81.2.69.142")
	fake.AssertNotLookedUp("8.8.8.8")
	fake.AssertLookupCount(1)
}

func TestAFakesLocationsAreCachedLikeAnyOther(t *testing.T) {
	client := newApp(t)
	fake := geoiptest.New(t, client).Respond("81.2.69.142", geoip.Location{Country: "United Kingdom"})
	visitor := client.WithIP("81.2.69.142")

	visitor.Get("/country").AssertOK()
	visitor.Get("/country").AssertOK()

	fake.AssertLookupCount(1)
}

func TestAnAddressWithoutAnAnswerGetsTheDefaultLocation(t *testing.T) {
	client := newApp(t)
	fake := geoiptest.New(t, client)

	location, err := geoip.Locate(client.Context(), "8.8.8.8")
	if err != nil {
		t.Fatal(err)
	}
	if !location.Default || location.City != "New Haven" {
		t.Errorf("got %+v", location)
	}
	if got := fake.Lookups(); len(got) != 1 || got[0] != "8.8.8.8" {
		t.Errorf("Lookups = %v", got)
	}
}

func TestRespondToAllAnswersEveryAddress(t *testing.T) {
	client := newApp(t)
	geoiptest.New(t, client).
		RespondToAll(geoip.Location{ISOCode: "DE", Country: "Germany"}).
		Respond("8.8.8.8", geoip.Location{ISOCode: "US", Country: "United States"})

	for ip, want := range map[string]string{"1.1.1.1": "Germany", "8.8.8.8": "United States"} {
		location, err := geoip.Locate(client.Context(), ip)
		if err != nil {
			t.Fatal(err)
		}
		if location.Country != want || location.IP != ip {
			t.Errorf("%s: got %+v", ip, location)
		}
	}
}

func TestFailMakesALookupFail(t *testing.T) {
	client := newApp(t)
	fake := geoiptest.New(t, client).
		Respond("8.8.8.8", geoip.Location{Country: "United States"}).
		Fail("8.8.8.8", errors.New("down"))

	location, _ := geoip.Locate(client.Context(), "8.8.8.8")
	if !location.Default {
		t.Errorf("got %+v", location)
	}
	if _, err := fake.Locate(client.Context(), "8.8.8.8"); err == nil || err.Error() != "down" {
		t.Errorf("Locate = %v", err)
	}
	if _, err := fake.Locate(client.Context(), "9.9.9.9"); !errors.Is(err, geoiptest.ErrNotFaked) {
		t.Errorf("Locate = %v", err)
	}
}

func TestPrivateAddressesNeverReachTheFake(t *testing.T) {
	client := newApp(t)
	fake := geoiptest.New(t, client)

	client.WithIP("127.0.0.1").Get("/country").AssertOK().AssertSee("United States USD")

	fake.AssertNothingLookedUp()
}

func TestTheFakeIsRemovedWhenTheTestEnds(t *testing.T) {
	client := newApp(t)
	t.Run("faked", func(t *testing.T) {
		geoiptest.New(t, client)
		if _, err := geoip.Locate(client.Context(), "8.8.8.8"); err != nil {
			t.Fatal(err)
		}
	})

	if _, err := geoip.Locate(client.Context(), "8.8.4.4"); !errors.Is(err, geoip.ErrNoService) {
		t.Errorf("got %v, want ErrNoService once the fake is gone", err)
	}
}

func TestAssertionsFail(t *testing.T) {
	client := newApp(t)
	r := &recorder{TB: t}
	fake := geoiptest.New(r, client).Respond("8.8.8.8", geoip.Location{})
	geoip.Locate(client.Context(), "8.8.8.8")

	for name, assert := range map[string]func(){
		"AssertLookedUp":        func() { fake.AssertLookedUp("1.1.1.1") },
		"AssertNotLookedUp":     func() { fake.AssertNotLookedUp("8.8.8.8") },
		"AssertLookupCount":     func() { fake.AssertLookupCount(2) },
		"AssertNothingLookedUp": fake.AssertNothingLookedUp,
	} {
		r.failed = false
		assert()
		if !r.failed {
			t.Errorf("%s didn't fail", name)
		}
	}
}
