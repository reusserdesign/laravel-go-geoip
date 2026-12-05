package geoip

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/oschwald/maxminddb-golang/v2"
	"go.laravel.com/httpclient"
)

// geoLite2URL is the GeoLite2 City download, for a license key.
const geoLite2URL = "https://download.maxmind.com/app/geoip_download?edition_id=GeoLite2-City&license_key=%s&suffix=tar.gz"

// MaxMindDatabase is the maxmind_database service: it looks addresses up in
// a GeoIP2 or GeoLite2 City database file, and geoip:update downloads a new
// one. The database is opened on first use and kept open.
type MaxMindDatabase struct {
	config MaxMindDatabaseConfig

	mu     sync.RWMutex
	reader *maxminddb.Reader
}

// NewMaxMindDatabase returns the service for cfg.
func NewMaxMindDatabase(cfg MaxMindDatabaseConfig) *MaxMindDatabase {
	if len(cfg.Locales) == 0 {
		cfg.Locales = []string{"en"}
	}

	return &MaxMindDatabase{config: cfg}
}

// Locate returns ip's location in the database, or [ErrAddressNotFound].
func (m *MaxMindDatabase) Locate(_ context.Context, ip string) (*Location, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return nil, fmt.Errorf("geoip: %q isn't an IP address", ip)
	}
	if err := m.open(); err != nil {
		return nil, err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	result := m.reader.Lookup(addr)
	if err := result.Err(); err != nil {
		return nil, err
	}
	if !result.Found() {
		return nil, ErrAddressNotFound
	}
	var record cityRecord
	if err := result.Decode(&record); err != nil {
		return nil, err
	}

	return record.location(ip, m.config.Locales), nil
}

// open opens the database unless it's open.
func (m *MaxMindDatabase) open() error {
	m.mu.RLock()
	open := m.reader != nil
	m.mu.RUnlock()
	if open {
		return nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reader != nil {
		return nil
	}
	reader, err := maxminddb.Open(m.config.DatabasePath)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("geoip: there is no MaxMind database at %s: run geoip:update", m.config.DatabasePath)
	}
	if err != nil {
		return fmt.Errorf("geoip: opening the MaxMind database: %w", err)
	}
	m.reader = reader

	return nil
}

// Close closes the database. The next lookup opens it again.
func (m *MaxMindDatabase) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.reader == nil {
		return nil
	}
	err := m.reader.Close()
	m.reader = nil

	return err
}

// Update downloads the database from UpdateURL, or the GeoLite2 City
// database for LicenseKey, and replaces the file at DatabasePath with the
// .mmdb file in the archive. Lookups use the new database right away.
func (m *MaxMindDatabase) Update(ctx context.Context) (string, error) {
	path := m.config.DatabasePath
	if path == "" {
		return "", errors.New("geoip: the database path isn't set: set GEOIP_DATABASE_PATH")
	}
	source := m.config.UpdateURL
	if source == "" {
		if m.config.LicenseKey == "" {
			return "", errors.New("geoip: downloading GeoLite2 needs a license key: set MAXMIND_LICENSE_KEY")
		}
		source = fmt.Sprintf(geoLite2URL, url.QueryEscape(m.config.LicenseKey))
	}

	res, err := httpclient.Header("User-Agent", "Laravel-GeoIP").Stream(ctx, http.MethodGet, source)
	if err != nil {
		return "", fmt.Errorf("geoip: downloading the database: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("geoip: downloading the database: the server answered %d %s", res.StatusCode, http.StatusText(res.StatusCode))
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".geoip-*.mmdb")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if err := extractDatabase(res.Body, tmp); err != nil {
		tmp.Close()

		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	// Refuse a file that isn't a database before it replaces a good one.
	check, err := maxminddb.Open(tmp.Name())
	if err != nil {
		return "", fmt.Errorf("geoip: the downloaded database doesn't open: %w", err)
	}
	check.Close()
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return "", err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", err
	}
	if m.reader != nil {
		m.reader.Close()
		m.reader = nil
	}

	return fmt.Sprintf("Database file (%s) updated.", path), nil
}

// extractDatabase copies the first .mmdb file in the .tar.gz archive r to w.
func extractDatabase(r io.Reader, w io.Writer) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("geoip: the download isn't a .tar.gz archive: %w", err)
	}
	defer gz.Close()
	archive := tar.NewReader(gz)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			return errors.New("geoip: database file could not be found within archive")
		}
		if err != nil {
			return fmt.Errorf("geoip: reading the archive: %w", err)
		}
		if header.Typeflag == tar.TypeReg && strings.EqualFold(filepath.Ext(header.Name), ".mmdb") {
			_, err := io.Copy(w, archive)

			return err
		}
	}
}
