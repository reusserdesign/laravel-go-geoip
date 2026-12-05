package geoip

// cityRecord is the part of a GeoIP2 City record the MaxMind services read,
// from a database or the web service, which share field names.
type cityRecord struct {
	City struct {
		Names map[string]string `maxminddb:"names" json:"names"`
	} `maxminddb:"city" json:"city"`
	Continent struct {
		Code string `maxminddb:"code" json:"code"`
	} `maxminddb:"continent" json:"continent"`
	Country struct {
		ISOCode string            `maxminddb:"iso_code" json:"iso_code"`
		Names   map[string]string `maxminddb:"names" json:"names"`
	} `maxminddb:"country" json:"country"`
	Location struct {
		Latitude  float64 `maxminddb:"latitude" json:"latitude"`
		Longitude float64 `maxminddb:"longitude" json:"longitude"`
		TimeZone  string  `maxminddb:"time_zone" json:"time_zone"`
	} `maxminddb:"location" json:"location"`
	Postal struct {
		Code string `maxminddb:"code" json:"code"`
	} `maxminddb:"postal" json:"postal"`
	Subdivisions []struct {
		ISOCode string            `maxminddb:"iso_code" json:"iso_code"`
		Names   map[string]string `maxminddb:"names" json:"names"`
	} `maxminddb:"subdivisions" json:"subdivisions"`
}

// location returns the record as a Location for ip, naming places in the
// first of locales that has a name, as GeoIP2's PHP models do, with the
// names in every locale as its localizations.
func (r *cityRecord) location(ip string, locales []string) *Location {
	var stateCode string
	var stateNames map[string]string
	if n := len(r.Subdivisions); n > 0 {
		// The most specific subdivision is the last.
		stateCode, stateNames = r.Subdivisions[n-1].ISOCode, r.Subdivisions[n-1].Names
	}
	localizations := make(map[string]Localization, len(locales))
	for _, locale := range locales {
		localizations[locale] = Localization{
			Country:   r.Country.Names[locale],
			StateName: stateNames[locale],
			City:      r.City.Names[locale],
		}
	}

	return &Location{
		IP:            ip,
		ISOCode:       r.Country.ISOCode,
		Country:       name(r.Country.Names, locales),
		City:          name(r.City.Names, locales),
		State:         stateCode,
		StateName:     name(stateNames, locales),
		PostalCode:    r.Postal.Code,
		Lat:           r.Location.Latitude,
		Lon:           r.Location.Longitude,
		Timezone:      r.Location.TimeZone,
		Continent:     r.Continent.Code,
		Localizations: localizations,
	}
}

// name returns the name in the first of locales that has one.
func name(names map[string]string, locales []string) string {
	for _, locale := range locales {
		if n := names[locale]; n != "" {
			return n
		}
	}

	return ""
}
