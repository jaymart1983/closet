package domain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	openMeteoGeocodeURL  = "https://geocoding-api.open-meteo.com/v1/search"
	openMeteoForecastURL = "https://api.open-meteo.com/v1/forecast"
)

// GeocodeResult holds a resolved location from Open-Meteo Geocoding API.
type GeocodeResult struct {
	Name      string  `json:"name"`
	Admin1    string  `json:"admin1"`
	Country   string  `json:"country"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// DisplayLabel formats a human-friendly place string like "Austin, Texas, United States".
func (g GeocodeResult) DisplayLabel() string {
	parts := make([]string, 0, 3)
	if g.Name != "" {
		parts = append(parts, g.Name)
	}
	if g.Admin1 != "" && !strings.EqualFold(g.Admin1, g.Name) {
		parts = append(parts, g.Admin1)
	}
	if g.Country != "" {
		parts = append(parts, g.Country)
	}
	return strings.Join(parts, ", ")
}

// WeatherClient fetches free live weather and geocoding via Open-Meteo (zero API key required).
type WeatherClient struct {
	httpClient *http.Client
}

// NewWeatherClient creates a WeatherClient with sensible timeouts.
func NewWeatherClient() *WeatherClient {
	return &WeatherClient{
		httpClient: &http.Client{Timeout: 8 * time.Second},
	}
}

// Geocode resolves a city, ZIP/postal code, or destination string to lat/lon.
func (w *WeatherClient) Geocode(ctx context.Context, query string) (*GeocodeResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, errors.New("location query is empty")
	}

	tryQuery := func(term string) (*GeocodeResult, error) {
		u := fmt.Sprintf("%s?name=%s&count=5&language=en&format=json", openMeteoGeocodeURL, url.QueryEscape(term))
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		resp, err := w.httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("geocoding status %d", resp.StatusCode)
		}
		var payload struct {
			Results []GeocodeResult `json:"results"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 256<<10)).Decode(&payload); err != nil {
			return nil, err
		}
		if len(payload.Results) == 0 {
			return nil, errors.New("no matching location found")
		}
		return &payload.Results[0], nil
	}

	res, err := tryQuery(q)
	if err == nil {
		return res, nil
	}
	// If "City, State" failed, retry with the city token before the comma.
	if idx := strings.Index(q, ","); idx > 0 {
		if fallback, err2 := tryQuery(strings.TrimSpace(q[:idx])); err2 == nil {
			return fallback, nil
		}
	}
	return nil, err
}

// FetchForecast retrieves current conditions and multi-day forecast for coordinates.
// If startDate/endDate are beyond Open-Meteo's 14-day window, it returns a seasonal note.
func (w *WeatherClient) FetchForecast(ctx context.Context, label string, lat, lon float64, tempUnit string, startDate, endDate string, days int) (*WeatherSnapshot, error) {
	unitParam := "fahrenheit"
	unitSym := "F"
	windUnit := "mph"
	if strings.EqualFold(tempUnit, "C") {
		unitParam = "celsius"
		unitSym = "C"
		windUnit = "kmh"
	}

	if days <= 0 {
		days = 5
	}
	if days > 14 {
		days = 14
	}

	// Check whether trip dates are > 14 days from today.
	now := time.Now().UTC()
	farFuture := false
	var parsedStart time.Time
	if startDate != "" {
		if t, err := time.Parse("2006-01-02", startDate); err == nil {
			parsedStart = t
			if t.Sub(now) > 13*24*time.Hour {
				farFuture = true
			}
		}
	}

	if farFuture {
		season := estimateSeason(lat, parsedStart.Month())
		return &WeatherSnapshot{
			Location:     label,
			Latitude:     lat,
			Longitude:    lon,
			TempUnit:     unitSym,
			Condition:    "Seasonal Estimate",
			Icon:         "calendar",
			SeasonalNote: fmt.Sprintf("Trip starts %s (>14 days out). Live daily forecast isn't published yet — plan for typical %s %s weather in %s (pack versatile layers).", startDate, parsedStart.Month().String(), season, label),
			Summary:      fmt.Sprintf("%s (%s %s seasonal outlook — exact daily forecast unlocks within 14 days of departure)", label, parsedStart.Month().String(), season),
			FetchedAt:    now.Format(time.RFC3339),
		}, nil
	}

	u := fmt.Sprintf(
		"%s?latitude=%.4f&longitude=%.4f&current=temperature_2m,apparent_temperature,weather_code,wind_speed_10m&daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,wind_speed_10m_max&temperature_unit=%s&wind_speed_unit=%s&timezone=auto&forecast_days=%d",
		openMeteoForecastURL, lat, lon, unitParam, windUnit, days,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := w.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("weather forecast status %d", resp.StatusCode)
	}

	var raw struct {
		Current struct {
			Temp      float64 `json:"temperature_2m"`
			FeelsLike float64 `json:"apparent_temperature"`
			Code      int     `json:"weather_code"`
			Wind      float64 `json:"wind_speed_10m"`
		} `json:"current"`
		Daily struct {
			Time       []string  `json:"time"`
			Code       []int     `json:"weather_code"`
			Max        []float64 `json:"temperature_2m_max"`
			Min        []float64 `json:"temperature_2m_min"`
			PrecipProb []int     `json:"precipitation_probability_max"`
			WindMax    []float64 `json:"wind_speed_10m_max"`
		} `json:"daily"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 512<<10)).Decode(&raw); err != nil {
		return nil, err
	}

	cond, icon := DescribeWMOCode(raw.Current.Code)
	outDays := make([]WeatherDay, 0, len(raw.Daily.Time))
	for i, dt := range raw.Daily.Time {
		// Filter to start..end if both fall inside forecast range
		if startDate != "" && dt < startDate {
			continue
		}
		if endDate != "" && dt > endDate {
			continue
		}
		dCode := 0
		if i < len(raw.Daily.Code) {
			dCode = raw.Daily.Code[i]
		}
		dCond, dIcon := DescribeWMOCode(dCode)
		var hi, lo, wind float64
		var pop int
		if i < len(raw.Daily.Max) {
			hi = math.Round(raw.Daily.Max[i])
		}
		if i < len(raw.Daily.Min) {
			lo = math.Round(raw.Daily.Min[i])
		}
		if i < len(raw.Daily.PrecipProb) {
			pop = raw.Daily.PrecipProb[i]
		}
		if i < len(raw.Daily.WindMax) {
			wind = math.Round(raw.Daily.WindMax[i])
		}
		outDays = append(outDays, WeatherDay{
			Date:         dt,
			TempHigh:     hi,
			TempLow:      lo,
			PrecipProb:   pop,
			WeatherCode:  dCode,
			Condition:    dCond,
			Icon:         dIcon,
			WindSpeedMax: wind,
		})
	}
	// If date filtering left empty, include full returned days
	if len(outDays) == 0 {
		for i, dt := range raw.Daily.Time {
			dCode := 0
			if i < len(raw.Daily.Code) {
				dCode = raw.Daily.Code[i]
			}
			dCond, dIcon := DescribeWMOCode(dCode)
			var hi, lo, wind float64
			var pop int
			if i < len(raw.Daily.Max) {
				hi = math.Round(raw.Daily.Max[i])
			}
			if i < len(raw.Daily.Min) {
				lo = math.Round(raw.Daily.Min[i])
			}
			if i < len(raw.Daily.PrecipProb) {
				pop = raw.Daily.PrecipProb[i]
			}
			if i < len(raw.Daily.WindMax) {
				wind = math.Round(raw.Daily.WindMax[i])
			}
			outDays = append(outDays, WeatherDay{
				Date:         dt,
				TempHigh:     hi,
				TempLow:      lo,
				PrecipProb:   pop,
				WeatherCode:  dCode,
				Condition:    dCond,
				Icon:         dIcon,
				WindSpeedMax: wind,
			})
		}
	}

	summary := fmt.Sprintf("%s: %.0f°%s (%s, feels like %.0f°%s, wind %.0f %s)",
		label, math.Round(raw.Current.Temp), unitSym, cond, math.Round(raw.Current.FeelsLike), unitSym, math.Round(raw.Current.Wind), windUnit)
	if len(outDays) > 0 {
		d0 := outDays[0]
		summary += fmt.Sprintf(" · Today %.0f°/%.0f°%s", d0.TempHigh, d0.TempLow, unitSym)
		if d0.PrecipProb >= 20 {
			summary += fmt.Sprintf(" (%d%% rain)", d0.PrecipProb)
		}
	}

	return &WeatherSnapshot{
		Location:    label,
		Latitude:    lat,
		Longitude:   lon,
		TempUnit:    unitSym,
		CurrentTemp: math.Round(raw.Current.Temp),
		FeelsLike:   math.Round(raw.Current.FeelsLike),
		WindSpeed:   math.Round(raw.Current.Wind),
		Condition:   cond,
		Icon:        icon,
		Summary:     summary,
		Days:        outDays,
		FetchedAt:   now.Format(time.RFC3339),
	}, nil
}

// DescribeWMOCode translates WMO weather interpretation codes to human text and icon slug.
func DescribeWMOCode(code int) (string, string) {
	switch code {
	case 0:
		return "Clear sky", "sun"
	case 1:
		return "Mainly clear", "sun"
	case 2:
		return "Partly cloudy", "cloud-sun"
	case 3:
		return "Overcast", "cloud"
	case 45, 48:
		return "Foggy", "cloud"
	case 51, 53, 55:
		return "Light drizzle", "rain"
	case 56, 57:
		return "Freezing drizzle", "rain"
	case 61, 63, 65:
		return "Rain", "rain"
	case 66, 67:
		return "Freezing rain", "rain"
	case 71, 73, 75, 77:
		return "Snow", "snow"
	case 80, 81, 82:
		return "Rain showers", "rain"
	case 85, 86:
		return "Snow showers", "snow"
	case 95, 96, 99:
		return "Thunderstorms", "storm"
	default:
		return "Variable", "cloud-sun"
	}
}

func estimateSeason(lat float64, m time.Month) string {
	north := lat >= 0
	switch m {
	case time.December, time.January, time.February:
		if north {
			return "winter"
		}
		return "summer"
	case time.March, time.April, time.May:
		if north {
			return "spring"
		}
		return "autumn"
	case time.June, time.July, time.August:
		if north {
			return "summer"
		}
		return "winter"
	default:
		if north {
			return "autumn"
		}
		return "spring"
	}
}
