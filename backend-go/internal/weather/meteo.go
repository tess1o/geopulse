package weather

import (
	"encoding/json/v2"
	"errors"
	"net/url"
	"time"
)

// meteo is Open-Meteo.
type meteo struct{}

const meteoVariables = "temperature_2m,relative_humidity_2m,apparent_temperature,precipitation,rain,snowfall,weather_code,cloud_cover," +
	"wind_speed_10m,wind_gusts_10m,wind_direction_10m,pressure_msl"

// meteoTime is how Open-Meteo writes times, which are in UTC when that is asked for.
const meteoTime = "2006-01-02T15:04"

func (meteo) archiveName() string { return "archive" }

func meteoQuery(p *provider, at position) url.Values {
	query := url.Values{"latitude": {number(at.lat)}, "longitude": {number(at.lon)}, "timezone": {"UTC"}}
	if p.secret != "" {
		query.Set("apikey", p.secret)
	}
	return query
}

func (meteo) hourly(p *provider, at position, hours []time.Time) (address string, query url.Values) {
	first, last := hours[0], hours[len(hours)-1]
	query = meteoQuery(p, at)
	query.Set("hourly", meteoVariables)
	if time.Since(last) > 48*time.Hour {
		query.Set("start_date", first.Format(time.DateOnly))
		query.Set("end_date", last.Format(time.DateOnly))
		return p.archive + "/v1/archive", query
	}
	query.Set("start_hour", first.Format(meteoTime))
	query.Set("end_hour", last.Format(meteoTime))
	return p.forecast + "/v1/forecast", query
}

var london = position{51.5074, -0.1278}

func (m meteo) tests(p *provider) (forecast, archive string, forecastQuery, archiveQuery url.Values) {
	forecastQuery = meteoQuery(p, london)
	forecastQuery.Set("current", meteoVariables)
	archive, archiveQuery = m.hourly(p, london, []time.Time{time.Now().UTC().AddDate(0, 0, -5)})
	return p.forecast + "/v1/forecast", archive, forecastQuery, archiveQuery
}

// at returns a value of a list that may be shorter than the list of times.
func at[T any](values []*T, i int) *T {
	if i < len(values) {
		return values[i]
	}
	return nil
}

func (meteo) parse(body []byte) (map[time.Time]*sample, error) {
	var answer struct {
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
		Timezone  *string  `json:"timezone"`
		Hourly    struct {
			Time                []string   `json:"time"`
			Code                []*float64 `json:"weather_code"`
			Temperature         []*float64 `json:"temperature_2m"`
			ApparentTemperature []*float64 `json:"apparent_temperature"`
			Humidity            []*float64 `json:"relative_humidity_2m"`
			Precipitation       []*float64 `json:"precipitation"`
			Rain                []*float64 `json:"rain"`
			Snowfall            []*float64 `json:"snowfall"`
			CloudCover          []*float64 `json:"cloud_cover"`
			WindSpeed           []*float64 `json:"wind_speed_10m"`
			WindGust            []*float64 `json:"wind_gusts_10m"`
			WindDirection       []*float64 `json:"wind_direction_10m"`
			Pressure            []*float64 `json:"pressure_msl"`
		} `json:"hourly"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, errors.New("not the expected JSON")
	}
	samples := map[time.Time]*sample{}
	h := &answer.Hourly
	for i, text := range h.Time {
		hour, err := time.Parse(meteoTime, text)
		if err != nil {
			return nil, errors.New("invalid time")
		}
		s := &sample{providerLat: answer.Latitude, providerLon: answer.Longitude, timezone: answer.Timezone,
			temperature: at(h.Temperature, i), apparentTemperature: at(h.ApparentTemperature, i), humidity: at(h.Humidity, i), precipitation: at(h.Precipitation, i),
			rain: at(h.Rain, i), snowfall: at(h.Snowfall, i), cloudCover: at(h.CloudCover, i), windSpeed: at(h.WindSpeed, i), windGust: at(h.WindGust, i),
			windDirection: at(h.WindDirection, i), pressure: at(h.Pressure, i)}
		if code := at(h.Code, i); code != nil {
			s.code = new(int(*code))
		}
		samples[hour] = s
	}
	return samples, nil
}
