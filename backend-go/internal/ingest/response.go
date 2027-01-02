package ingest

//openapi:schema -
type healthResponse struct {
	Status string `json:"status"`
}

//openapi:schema OverlandResultResponse
type overlandResult struct {
	Result string `json:"result"`
}

//openapi:schema GpsIngestionResponse
type appResponse struct {
	Status string `json:"status"`
	Data   string `json:"data"`
}

//openapi:schema DawarichStatsResponse
type statsResponse struct {
	TotalDistance  int           `json:"totalDistanceKm"`
	Points         int64         `json:"totalPointsTracked"`
	GeocodedPoints int64         `json:"totalReverseGeocodedPoints"`
	Countries      int           `json:"totalCountriesVisited"`
	Cities         int           `json:"totalCitiesVisited"`
	Years          []yearlyStats `json:"yearlyStats"`
}

//openapi:schema DawarichYearlyStats
type yearlyStats struct {
	Year      int          `json:"year"`
	Distance  int          `json:"totalDistanceKm"`
	Countries int          `json:"totalCountriesVisited"`
	Cities    int          `json:"totalCitiesVisited"`
	Months    monthlyStats `json:"monthlyDistanceKm"`
}

//openapi:schema DawarichMonthlyDistanceKm
type monthlyStats struct {
	January   int `json:"january"`
	February  int `json:"february"`
	March     int `json:"march"`
	April     int `json:"april"`
	May       int `json:"may"`
	June      int `json:"june"`
	July      int `json:"july"`
	August    int `json:"august"`
	September int `json:"september"`
	October   int `json:"october"`
	November  int `json:"november"`
	December  int `json:"december"`
}
