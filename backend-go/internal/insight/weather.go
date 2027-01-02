package insight

import "time"

// Weather is what all samples of a user say.
//
//openapi:schema WeatherInsights
type Weather struct {
	Samples    int64      `json:"samplesCount"`
	Coldest    *Sample    `json:"coldestTemperature"`
	Hottest    *Sample    `json:"hottestTemperature"`
	Average    *float64   `json:"averageTemperature"`
	WettestDay *RainyDay  `json:"wettestDay"`
	Rainy      int64      `json:"rainySamplesCount"`
	Snowy      int64      `json:"snowySamplesCount"`
	Windiest   *Sample    `json:"windiestSample"`
	Dominant   *Condition `json:"dominantCondition"`
	Start      time.Time  `json:"weatherCoverageStart"`
	End        time.Time  `json:"weatherCoverageEnd"`
}

//openapi:schema WeatherSampleInsight
type Sample struct {
	ObservedAt    time.Time `json:"observedAt"`
	Latitude      float64   `json:"latitude"`
	Longitude     float64   `json:"longitude"`
	WeatherCode   *int      `json:"weatherCode"`
	Condition     string    `json:"condition" db:"-"`
	Temperature   *float64  `json:"temperature"`
	Precipitation *float64  `json:"precipitation"`
	Snowfall      *float64  `json:"snowfall"`
	WindSpeed     *float64  `json:"windSpeed"`
}

//openapi:schema WeatherDailyPrecipitationInsight
type RainyDay struct {
	Date          string  `json:"date"`
	Precipitation float64 `json:"precipitation"`
}

//openapi:schema WeatherConditionInsight
type Condition struct {
	WeatherCode int    `json:"weatherCode"` // the lowest of those with this label
	Label       string `json:"label"`
	Severity    string `json:"severity"`
	Samples     int64  `json:"samplesCount"`
}

// conditions name the codes of the World Meteorological Organization that weather providers use.
var conditions = map[int]Condition{}

func init() {
	for _, c := range []struct {
		label, severity string
		codes           []int
	}{
		{"Clear", "clear", []int{0}}, {"Partly cloudy", "cloud", []int{1, 2}}, {"Cloudy", "cloud", []int{3}}, {"Fog", "fog", []int{45, 48}}, {"Drizzle", "rain", []int{51, 53, 55, 56, 57}},
		{"Rain", "rain", []int{61, 63, 65, 66, 67}}, {"Snow", "snow", []int{71, 73, 75, 77}}, {"Rain showers", "rain", []int{80, 81, 82}}, {"Snow showers", "snow", []int{85, 86}}, {"Storm", "storm", []int{95, 96, 99}},
	} {
		for _, code := range c.codes {
			conditions[code] = Condition{Label: c.label, Severity: c.severity}
		}
	}
}

func condition(code *int) Condition {
	if code != nil {
		if c, ok := conditions[*code]; ok {
			return c
		}
	}
	return Condition{Label: "Weather", Severity: "cloud"}
}
