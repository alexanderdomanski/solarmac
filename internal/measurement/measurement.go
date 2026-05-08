// Package measurement retrieves and parses solar power metrics from inverter status pages.
// It extracts current power, daily energy, and total energy values via HTTP requests.
package measurement

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

// Measurement key constants for accessing values in the returned map.
const (
	KeyPowerNow    = "power_now_W"
	KeyEnergyToday = "energy_today_kWh"
	KeyEnergyTotal = "energy_total_kWh"
)

// httpClient is reused across all HTTP requests for connection pooling and efficiency.
var httpClient = &http.Client{
	Timeout: 10 * time.Second,
}

// Pre-compiled regex patterns for extracting measurements.
var (
	rePowerNow    = regexp.MustCompile(`var webdata_now_p = "([^"]+)";`)
	reEnergyToday = regexp.MustCompile(`var webdata_today_e = "([^"]+)";`)
	reEnergyTotal = regexp.MustCompile(`var webdata_total_e = "([^"]+)";`)
)

// measurementDefinition defines a key and compiled regex pattern for extracting a measurement value.
type measurementDefinition struct {
	key   string
	regex *regexp.Regexp
}

// fetchUrlWithBasicAuth performs an HTTP GET request with basic authentication.
func fetchUrlWithBasicAuth(client *http.Client, url string, username string, password string) (string, error) {
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}

	req.SetBasicAuth(username, password)

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	return string(body), nil
}

// extractValue extracts the first captured group from a regex match in the data string.
func extractValue(data string, re *regexp.Regexp) (string, error) {
	match := re.FindStringSubmatch(data)

	if len(match) >= 2 {
		return match[1], nil
	}
	return "", fmt.Errorf("value not found")
}

// extractMeasurements parses multiple measurement values from data using regex patterns.
func extractMeasurements(data string, measurementDefinitions []measurementDefinition) (map[string]float64, error) {
	result := make(map[string]float64)

	for _, definition := range measurementDefinitions {
		value, err := extractValue(data, definition.regex)
		if err != nil {
			return nil, fmt.Errorf("could not extract value for key %s: %w", definition.key, err)
		}

		f, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, fmt.Errorf("could not parse measurement %s to float: %w", definition.key, err)
		}

		result[definition.key] = f
	}

	log.Printf("Got %+v", result)

	return result, nil
}

// GetMeasurements retrieves solar power metrics from the inverter status page.
// Returns a map with keys: KeyPowerNow, KeyEnergyToday, KeyEnergyTotal.
func GetMeasurements(url string, username string, password string) (map[string]float64, error) {
	return GetMeasurementsWithClient(httpClient, url, username, password)
}

// GetMeasurementsWithClient retrieves solar power metrics using the provided HTTP client.
// This allows for testing with mock clients.
func GetMeasurementsWithClient(client *http.Client, url string, username string, password string) (map[string]float64, error) {
	statusSite, err := fetchUrlWithBasicAuth(client, url, username, password)
	if err != nil {
		return nil, err
	}

	measurementDefinitions := []measurementDefinition{
		{KeyPowerNow, rePowerNow},       // Current power in watts
		{KeyEnergyToday, reEnergyToday}, // Today's energy in kWh
		{KeyEnergyTotal, reEnergyTotal}, // Total lifetime energy in kWh
	}

	return extractMeasurements(statusSite, measurementDefinitions)
}
