package weather

import (
	"encoding/json/v2"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// pirate is Pirate Weather, which has the API that Dark Sky had.
type pirate struct{}

func (pirate) archiveName() string { return "time machine" }

func pirateAddress(base string, p *provider, at position) string {
	return base + "/forecast/" + url.PathEscape(p.secret) + "/" + number(at.lat) + "," + number(at.lon)
}

// hourly asks for the whole day of the first hour. All hours are of the same day.
func (pirate) hourly(p *provider, at position, hours []time.Time) (address string, query url.Values) {
	return pirateAddress(p.archive, p, at) + "," + strconv.FormatInt(hours[0].Unix(), 10), url.Values{"units": {"ca"}, "exclude": {"currently,minutely,daily,alerts"}}
}

func (s pirate) tests(p *provider) (forecast, archive string, forecastQuery, archiveQuery url.Values) {
	archive, archiveQuery = s.hourly(p, london, []time.Time{time.Now().UTC().AddDate(0, 0, -5).Truncate(time.Hour)})
	return pirateAddress(p.forecast, p, london), archive, url.Values{"units": {"ca"}, "exclude": {"minutely,hourly,daily,alerts"}}, archiveQuery
}

type piratePoint struct {
	Time                *int64   `json:"time"`
	Icon                string   `json:"icon"`
	PrecipType          string   `json:"precipType"`
	PrecipIntensity     *float64 `json:"precipIntensity"`
	RainIntensity       *float64 `json:"rainIntensity"`
	SnowIntensity       *float64 `json:"snowIntensity"`
	Temperature         *float64 `json:"temperature"`
	ApparentTemperature *float64 `json:"apparentTemperature"`
	Humidity            *float64 `json:"humidity"` // 0 to 1
	Pressure            *float64 `json:"pressure"`
	WindSpeed           *float64 `json:"windSpeed"`
	WindGust            *float64 `json:"windGust"`
	WindBearing         *float64 `json:"windBearing"`
	CloudCover          *float64 `json:"cloudCover"` // 0 to 1
}

func (pirate) parse(body []byte) (map[time.Time]*sample, error) {
	var answer struct {
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
		Timezone  *string  `json:"timezone"`
		Hourly    struct {
			Data []piratePoint `json:"data"`
		} `json:"hourly"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, errors.New("not the expected JSON")
	}
	percent := func(share *float64) *float64 {
		if share == nil {
			return nil
		}
		return new(*share * 100)
	}
	samples := map[time.Time]*sample{}
	for i := range answer.Hourly.Data {
		p := &answer.Hourly.Data[i]
		if p.Time == nil {
			continue
		}
		s := &sample{providerLat: answer.Latitude, providerLon: answer.Longitude, timezone: answer.Timezone, code: p.code(),
			temperature: p.Temperature, apparentTemperature: p.ApparentTemperature, humidity: percent(p.Humidity), precipitation: p.PrecipIntensity,
			rain: p.RainIntensity, snowfall: p.SnowIntensity, cloudCover: percent(p.CloudCover), windSpeed: p.WindSpeed, windGust: p.WindGust,
			windDirection: p.WindBearing, pressure: p.Pressure}
		switch kind := plain(p.PrecipType); {
		case kind == "rain" && s.rain == nil:
			s.rain = p.PrecipIntensity
		case kind == "snow" && s.snowfall == nil:
			s.snowfall = p.PrecipIntensity
		}
		samples[time.Unix(*p.Time, 0).UTC().Truncate(time.Hour)] = s
	}
	return samples, nil
}

func plain(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// code is the number the WMO has for what the icon shows.
func (p *piratePoint) code() *int {
	icon, falls := plain(p.Icon), plain(p.PrecipType)
	shows := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(icon, word) {
				return true
			}
		}
		return false
	}
	switch {
	case shows("thunderstorm"):
		return new(95)
	case shows("sleet") || falls == "sleet":
		return new(67)
	case shows("snow") || falls == "snow":
		return new(71)
	case shows("rain", "precipitation") || falls == "rain":
		if shows("drizzle", "light-rain") {
			return new(51)
		}
		return new(61)
	case shows("fog", "mist", "haze", "smoke"):
		return new(45)
	case shows("cloudy"):
		if shows("partly", "mostly") {
			return new(2)
		}
		return new(3)
	case shows("clear"):
		return new(0)
	}
	return nil
}
