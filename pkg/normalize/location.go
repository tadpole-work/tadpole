package normalize

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"regexp"
	"slices"
	"strings"
	"sync"
)

type Locations struct {
	PlaceIDs  []string
	Countries []string
	Remote    bool
	Hybrid    bool
}

type place struct{ id, country string }

var gbCities = []string{
	"london", "manchester", "edinburgh", "glasgow", "cambridge", "oxford", "bristol", "leeds", "birmingham",
	"belfast", "cardiff", "reading", "guildford", "newcastle", "liverpool", "sheffield", "nottingham",
	"brighton", "southampton", "milton keynes", "york", "bath", "aberdeen", "dundee", "coventry", "leicester",
	"exeter", "norwich", "swansea", "chester", "warrington", "basingstoke", "slough", "watford", "stevenage",
	"bracknell", "farnborough", "cheltenham", "harwell", "didcot", "st albans", "chelmsford", "ipswich",
	"plymouth", "derby", "hull", "stoke", "wolverhampton", "sunderland", "durham", "lancaster", "canary wharf",
}

var gbAliases = map[string]string{
	"greater london": "london", "city of london": "london", "london city": "london", "central london": "london",
	"newcastle upon tyne": "newcastle", "stoke-on-trent": "stoke", "stoke on trent": "stoke",
}

var countryAliases = map[string]string{
	"united kingdom": "GB", "uk": "GB", "u.k.": "GB", "u.k": "GB", "great britain": "GB", "gb": "GB",
	"england": "GB", "scotland": "GB", "wales": "GB", "northern ireland": "GB", "gbr": "GB",
	"united states": "US", "united states of america": "US", "usa": "US", "us": "US", "u.s.": "US", "u.s.a.": "US",
	"canada": "CA", "can": "CA",
	"ireland": "IE", "netherlands": "NL", "the netherlands": "NL", "france": "FR", "germany": "DE",
	"switzerland": "CH", "singapore": "SG", "hong kong": "HK", "hong kong sar": "HK", "india": "IN",
	"australia": "AU", "japan": "JP", "china": "CN", "spain": "ES", "poland": "PL", "israel": "IL",
	"sweden": "SE", "denmark": "DK", "italy": "IT", "portugal": "PT", "united arab emirates": "AE", "uae": "AE",
	"brazil": "BR", "mexico": "MX", "south korea": "KR", "korea": "KR", "taiwan": "TW", "belgium": "BE",
	"austria": "AT", "czech republic": "CZ", "czechia": "CZ", "romania": "RO", "greece": "GR", "estonia": "EE",
	"finland": "FI", "norway": "NO", "south africa": "ZA", "philippines": "PH", "malaysia": "MY",
	"indonesia": "ID", "vietnam": "VN", "new zealand": "NZ", "argentina": "AR", "colombia": "CO",
	"chile": "CL", "ukraine": "UA", "serbia": "RS", "hungary": "HU", "bulgaria": "BG", "croatia": "HR",
	"lithuania": "LT", "latvia": "LV", "luxembourg": "LU", "turkey": "TR", "egypt": "EG", "nigeria": "NG",
	"kenya": "KE", "saudi arabia": "SA", "qatar": "QA", "cyprus": "CY", "malta": "MT", "armenia": "AM",
}

var foreignCityCountries = map[string]string{
	"new york": "US", "new york city": "US", "nyc": "US", "san francisco": "US", "seattle": "US",
	"chicago": "US", "boston": "US", "austin": "US", "los angeles": "US", "washington": "US",
	"washington dc": "US", "washington d.c.": "US", "mountain view": "US", "palo alto": "US",
	"menlo park": "US", "sunnyvale": "US", "san jose": "US", "denver": "US", "atlanta": "US", "miami": "US",
	"dallas": "US", "houston": "US", "philadelphia": "US", "pittsburgh": "US", "san mateo": "US",
	"redwood city": "US", "bellevue": "US", "princeton": "US", "stamford": "US", "greenwich": "US",
	"toronto": "CA", "vancouver": "CA", "montreal": "CA", "montréal": "CA", "waterloo": "CA",
	"ottawa": "CA", "calgary": "CA",
	"dublin": "IE", "amsterdam": "NL", "paris": "FR", "berlin": "DE", "munich": "DE", "frankfurt": "DE",
	"zurich": "CH", "zürich": "CH", "geneva": "CH", "bangalore": "IN", "bengaluru": "IN", "mumbai": "IN",
	"hyderabad": "IN", "pune": "IN", "gurgaon": "IN", "sydney": "AU", "melbourne": "AU", "tokyo": "JP",
	"shanghai": "CN", "beijing": "CN", "shenzhen": "CN", "barcelona": "ES", "madrid": "ES", "warsaw": "PL",
	"krakow": "PL", "kraków": "PL", "tel aviv": "IL", "stockholm": "SE", "copenhagen": "DK", "milan": "IT",
	"lisbon": "PT", "dubai": "AE", "abu dhabi": "AE", "sao paulo": "BR", "são paulo": "BR", "seoul": "KR",
	"taipei": "TW", "brussels": "BE", "vienna": "AT", "prague": "CZ", "bucharest": "RO", "athens": "GR",
	"tallinn": "EE", "helsinki": "FI", "oslo": "NO", "cape town": "ZA", "manila": "PH",
	"kuala lumpur": "MY", "mexico city": "MX", "buenos aires": "AR", "bogota": "CO", "limassol": "CY",
}

var extraPlaces = func() map[string]string {
	m := map[string]string{}
	for _, s := range []string{
		"alabama", "alaska", "arizona", "arkansas", "california", "colorado", "connecticut", "delaware", "florida",
		"georgia", "hawaii", "idaho", "illinois", "indiana", "iowa", "kansas", "kentucky", "louisiana", "maine",
		"maryland", "massachusetts", "michigan", "minnesota", "mississippi", "missouri", "montana", "nebraska",
		"nevada", "new hampshire", "new jersey", "new mexico", "north carolina", "north dakota", "ohio",
		"oklahoma", "oregon", "pennsylvania", "rhode island", "south carolina", "south dakota", "tennessee",
		"texas", "utah", "vermont", "virginia", "west virginia", "wisconsin", "wyoming", "district of columbia",
		"mclean", "honolulu", "salt lake city", "phoenix", "san diego", "portland", "minneapolis", "detroit",
		"columbus", "raleigh", "nashville", "charlotte", "irvine", "new york metro", "bay area", "sf bay",
		"santa clara", "cupertino", "redmond", "kirkland", "boulder", "hillsboro", "folsom", "san antonio", "st louis",
	} {
		m[s] = "US"
	}
	for _, s := range []string{"ontario", "british columbia", "quebec", "québec", "alberta", "manitoba", "nova scotia", "kitchener"} {
		m[s] = "CA"
	}
	for s, cc := range map[string]string{
		"sofia": "BG", "reykjavik": "IS", "reykjavík": "IS", "iceland": "IS", "costa rica": "CR", "kuwait": "KW",
		"san josé": "CR", "belgrade": "RS", "riga": "LV", "vilnius": "LT", "budapest": "HU", "zagreb": "HR",
		"tbilisi": "GE", "georgia (country)": "GE", "bahrain": "BH", "oman": "OM", "jordan": "JO", "pakistan": "PK",
		"bangladesh": "BD", "sri lanka": "LK", "thailand": "TH", "bangkok": "TH", "jakarta": "ID", "hanoi": "VN",
		"ho chi minh city": "VN", "lagos": "NG", "nairobi": "KE", "johannesburg": "ZA", "auckland": "NZ",
		"perth": "AU", "brisbane": "AU", "osaka": "JP", "guadalajara": "MX", "lima": "PE", "peru": "PE",
		"uruguay": "UY", "montevideo": "UY", "rotterdam": "NL", "the hague": "NL", "hamburg": "DE",
		"cologne": "DE", "lyon": "FR", "porto": "PT", "valencia": "ES", "gdansk": "PL", "wroclaw": "PL",
		"bratislava": "SK", "slovakia": "SK", "slovenia": "SI", "ljubljana": "SI", "cluj-napoca": "RO",
		"iasi": "RO", "kyiv": "UA", "puerto rico": "PR", "singapore city": "SG", "noida": "IN", "chennai": "IN",
		"delhi": "IN", "new delhi": "IN", "gurugram": "IN", "kolkata": "IN", "ahmedabad": "IN",
	} {
		m[s] = cc
	}
	return m
}()

var (
	usStates = toSet("AL AK AZ AR CA CO CT DE FL GA HI ID IL IN IA KS KY LA ME MD MA MI MN MS MO MT NE NV NH NJ NM NY NC ND OH OK OR PA RI SC SD TN TX UT VT VA WA WV WI WY DC")
	caProvs  = toSet("ON BC QC AB MB SK NS NB NL PE")

	splitLocation = regexp.MustCompile(`(?i)\s*(?:[,;/|()·•]|\s[-–—]\s|\s{2,}|\bor\b|\band\b)\s*`)
	remoteWord    = regexp.MustCompile(`(?i)\b(remote|distributed|anywhere|work from home|wfh)\b`)
	hybridWord    = regexp.MustCompile(`(?i)\bhybrid\b`)
)

var gazetteer = func() map[string]place {
	m := map[string]place{}
	for _, c := range gbCities {
		m[c] = place{"gb:" + strings.ReplaceAll(c, " ", "-"), "GB"}
	}
	for alias, c := range gbAliases {
		m[alias] = m[c]
	}
	for name, cc := range countryAliases {
		m[name] = place{strings.ToLower(cc), cc}
	}
	for name, cc := range foreignCityCountries {
		m[name] = place{strings.ToLower(cc), cc}
	}
	return m
}()

func toSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, f := range strings.Fields(s) {
		m[f] = true
	}
	return m
}

func ParseLocations(raw []string) Locations {
	var out Locations
	ids := map[string]bool{}
	countries := map[string]bool{}
	for _, s := range raw {
		if remoteWord.MatchString(s) {
			out.Remote = true
		}
		if hybridWord.MatchString(s) {
			out.Hybrid = true
		}
		local := parseOneLocation(s)
		for id := range local.ids {
			ids[id] = true
		}
		for cc := range local.countries {
			countries[cc] = true
		}
	}
	dropCountriesCoveredByCities(ids)
	for cc := range countries {
		if !hasCity(ids, strings.ToLower(cc)) {
			ids[strings.ToLower(cc)] = true
		}
	}
	out.PlaceIDs = sortedKeys(ids)
	out.Countries = sortedKeys(countries)
	return out
}

func hasCity(ids map[string]bool, country string) bool {
	for id := range ids {
		if strings.HasPrefix(id, country+":") {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func WorkMode(hint string, loc Locations) string {
	switch strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(hint, "-", ""), " ", "")) {
	case "remote":
		return "remote"
	case "hybrid":
		return "hybrid"
	case "onsite", "inoffice", "office":
		return "onsite"
	}
	switch {
	case loc.Remote && !loc.Hybrid:
		return "remote"
	case loc.Hybrid:
		return "hybrid"
	}
	return "unknown"
}

func dropCountriesCoveredByCities(ids map[string]bool) {
	for id := range ids {
		if cc, _, isCity := strings.Cut(id, ":"); isCity {
			delete(ids, cc)
		}
	}
}

type oneLocation struct {
	ids       map[string]bool
	countries map[string]bool
}

func parseOneLocation(s string) oneLocation {
	out := oneLocation{ids: map[string]bool{}, countries: map[string]bool{}}
	gbCityIDs := map[string]bool{}
	saysGB := false
	qualifiedAbroad := false
	hasCanada := strings.Contains(strings.ToLower(s), "canada")
	var unknown []string
	for _, tok := range splitLocation.Split(s, -1) {
		tok = strings.TrimSpace(tok)
		if tok == "" {
			continue
		}
		if len(tok) == 2 && tok == strings.ToUpper(tok) && tok != "UK" && tok != "US" {
			switch {
			case tok == "CA" && hasCanada:
				out.countries["CA"] = true
				qualifiedAbroad = true
			case usStates[tok]:
				out.countries["US"] = true
				qualifiedAbroad = true
			case caProvs[tok]:
				out.countries["CA"] = true
				qualifiedAbroad = true
			}
			continue
		}
		key := strings.ToLower(strings.Trim(tok, ". "))
		for _, affix := range []string{"remote ", "remote", "greater "} {
			key = strings.TrimPrefix(key, affix)
		}
		for _, affix := range []string{" remote", " locations", " location", " area", " metro"} {
			key = strings.TrimSuffix(key, affix)
		}
		key = strings.TrimSpace(key)
		if cc, ok := extraPlaces[key]; ok {
			out.countries[cc] = true
			continue
		}
		p, ok := gazetteer[key]
		if !ok {
			unknown = append(unknown, key)
			continue
		}
		_, isCountryName := countryAliases[key]
		switch {
		case p.id == "gb":
			saysGB = true
			out.countries["GB"] = true
		case strings.HasPrefix(p.id, "gb:"):
			gbCityIDs[p.id] = true
		default:
			out.ids[p.id] = true
			out.countries[p.country] = true
			qualifiedAbroad = qualifiedAbroad || isCountryName
		}
	}
	if saysGB || !qualifiedAbroad {
		for id := range gbCityIDs {
			out.ids[id] = true
			out.countries["GB"] = true
		}
	}
	if len(out.countries) == 0 {
		for _, key := range unknown {
			if cc, ok := worldCities()[key]; ok {
				out.ids[strings.ToLower(cc)] = true
				out.countries[cc] = true
			}
		}
	}
	return out
}

//go:embed cities.tsv.gz
var citiesTSV []byte

var notPlaces = map[string]bool{"apac": true, "central": true, "metro": true, "university": true, "campus": true,
	"office": true, "remote": true, "hybrid": true, "global": true, "field": true, "home": true}

var worldCities = sync.OnceValue(func() map[string]string {
	zr, err := gzip.NewReader(bytes.NewReader(citiesTSV))
	if err != nil {
		panic(err)
	}
	out := map[string]string{}
	lines := bufio.NewScanner(zr)
	for lines.Scan() {
		name, cc, ok := strings.Cut(lines.Text(), "\t")
		if ok && len([]rune(name)) >= 4 && !notPlaces[name] {
			out[name] = cc
		}
	}
	if err := lines.Err(); err != nil {
		panic(err)
	}
	return out
})
