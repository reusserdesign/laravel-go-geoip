package geoip

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"strings"

	"go.laravel.com/httpclient"
)

// MaxMindAPI is the maxmind_api service: MaxMind's GeoIP2 City web service,
// which it calls with the account ID and license key.
type MaxMindAPI struct {
	config MaxMindAPIConfig
}

// NewMaxMindAPI returns the service for cfg.
func NewMaxMindAPI(cfg MaxMindAPIConfig) *MaxMindAPI {
	if len(cfg.Locales) == 0 {
		cfg.Locales = []string{"en"}
	}

	return &MaxMindAPI{config: cfg}
}

// maxMindProblem is how the web service explains an error.
type maxMindProblem struct {
	Code  string `json:"code"`
	Error string `json:"error"`
}

// Locate asks the web service for ip's city.
func (m *MaxMindAPI) Locate(ctx context.Context, ip string) (*Location, error) {
	endpoint := m.config.Endpoint
	if endpoint == "" {
		endpoint = "https://" + cmp.Or(m.config.Host, "geoip.maxmind.com") + "/geoip/v2.1/city/"
	}
	res, err := httpclient.BasicAuth(m.config.UserID, m.config.LicenseKey).
		AcceptJSON().
		UserAgent("Laravel-GeoIP").
		Get(ctx, strings.TrimRight(endpoint, "/")+"/"+url.PathEscape(ip))
	if err != nil {
		return nil, fmt.Errorf("geoip: request failed (%w)", err)
	}
	if res.Failed() {
		// MaxMind explains errors as {"code": "...", "error": "..."}.
		problem, _ := res.JSON[maxMindProblem]()
		if problem.Code == "IP_ADDRESS_NOT_FOUND" || problem.Code == "IP_ADDRESS_RESERVED" {
			return nil, ErrAddressNotFound
		}

		return nil, fmt.Errorf("geoip: request failed (%d %s: %s)", res.Status, problem.Code, problem.Error)
	}
	record, err := res.JSON[cityRecord]()
	if err != nil {
		return nil, fmt.Errorf("geoip: request failed (%w)", err)
	}

	return record.location(ip, m.config.Locales), nil
}
