package geoip

import (
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"go.laravel.com/httpclient"
)

// ipAPIFields are the fields asked of ip-api: torann/geoip's 49663 (status,
// message, and country to timezone) and continentCode.
const ipAPIFields = 49663 | 2097152

// IPApi is the ipapi service: ip-api.com, or pro.ip-api.com with a key.
// Continents come from ip-api's continentCode, or else from the
// country-to-continent file geoip:update writes, or are Unknown.
type IPApi struct {
	config IPApiConfig

	mu         sync.Mutex
	continents map[string]string
}

// NewIPApi returns the service for cfg.
func NewIPApi(cfg IPApiConfig) *IPApi {
	return &IPApi{config: cfg}
}

// ipAPIAnswer is what ip-api answers.
type ipAPIAnswer struct {
	Status        string  `json:"status"`
	Message       string  `json:"message"`
	Country       string  `json:"country"`
	CountryCode   string  `json:"countryCode"`
	Region        string  `json:"region"`
	RegionName    string  `json:"regionName"`
	City          string  `json:"city"`
	Zip           string  `json:"zip"`
	Lat           float64 `json:"lat"`
	Lon           float64 `json:"lon"`
	Timezone      string  `json:"timezone"`
	ContinentCode string  `json:"continentCode"`
}

// base returns the service's base URL.
func (s *IPApi) base() string {
	switch {
	case s.config.Endpoint != "":
		return strings.TrimRight(s.config.Endpoint, "/") + "/"
	case s.config.Key == "":
		return "http://ip-api.com/"
	case s.config.Secure:
		return "https://pro.ip-api.com/"
	default:
		return "http://pro.ip-api.com/"
	}
}

// Locate asks ip-api for ip.
func (s *IPApi) Locate(ctx context.Context, ip string) (*Location, error) {
	query := url.Values{
		"fields": {strconv.Itoa(ipAPIFields)},
		"lang":   {cmp.Or(s.config.Lang, "en")},
	}
	if s.config.Key != "" {
		query.Set("key", s.config.Key)
	}
	res, err := httpclient.UserAgent("Laravel-GeoIP").Query(query).
		Get(ctx, s.base()+"json/"+url.PathEscape(ip))
	if err != nil {
		return nil, fmt.Errorf("geoip: request failed (%w)", err)
	}
	if err := res.EnsureSuccessful(); err != nil {
		return nil, fmt.Errorf("geoip: request failed (%w)", err)
	}
	answer, err := res.JSON[ipAPIAnswer]()
	if err != nil {
		return nil, fmt.Errorf("geoip: request failed (%w)", err)
	}
	if answer.Status != "success" {
		return nil, fmt.Errorf("geoip: request failed (%s)", answer.Message)
	}

	return &Location{
		IP:         ip,
		ISOCode:    answer.CountryCode,
		Country:    answer.Country,
		City:       answer.City,
		State:      answer.Region,
		StateName:  answer.RegionName,
		PostalCode: answer.Zip,
		Lat:        answer.Lat,
		Lon:        answer.Lon,
		Timezone:   answer.Timezone,
		Continent:  cmp.Or(answer.ContinentCode, s.continent(answer.CountryCode)),
	}, nil
}

// continent returns the continent of the country with code from the
// continent file, or Unknown.
func (s *IPApi) continent(code string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.continents == nil {
		s.continents = map[string]string{}
		if raw, err := os.ReadFile(s.config.ContinentPath); err == nil {
			_ = json.Unmarshal(raw, &s.continents)
		}
	}

	return cmp.Or(s.continents[code], "Unknown")
}

// Update downloads the CSV of countries and continents from ContinentURL
// and writes it to ContinentPath as JSON.
func (s *IPApi) Update(ctx context.Context) (string, error) {
	path := s.config.ContinentPath
	if path == "" {
		return "", errors.New("geoip: the continent path isn't set")
	}
	res, err := httpclient.UserAgent("Laravel-GeoIP").Get(ctx, s.config.ContinentURL)
	if err != nil {
		return "", fmt.Errorf("geoip: downloading the continents: %w", err)
	}
	if err := res.EnsureSuccessful(); err != nil {
		return "", fmt.Errorf("geoip: downloading the continents: %w", err)
	}

	reader := csv.NewReader(strings.NewReader(res.Text()))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		return "", fmt.Errorf("geoip: reading the continents: %w", err)
	}
	continents := map[string]string{}
	for i, row := range rows {
		// The first row is the header.
		if i == 0 || len(row) < 2 {
			continue
		}
		continents[strings.TrimSpace(row[0])] = strings.TrimSpace(row[1])
	}
	raw, err := json.Marshal(continents)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		return "", err
	}

	s.mu.Lock()
	s.continents = continents
	s.mu.Unlock()

	return fmt.Sprintf("Continent file (%s) updated.", path), nil
}
