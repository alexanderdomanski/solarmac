package main

import (
	"errors"
	"fmt"
	"io/ioutil"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/caseymrm/menuet"
)

const (
	URL         = "http://192.168.4.140/status.html"
	USERNAME    = "admin"
	PASSWORD    = "admin"
	UPDATE_TIME = 5 * time.Second
)

type measurementDefinition struct {
	key   string
	regex string
}

func fetchUrlWithBasicAuth(url string, username string, password string) (string, error) {
	// Create a new HTTP client
	client := &http.Client{}

	// Create a new HTTP request
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}

	// Set Basic Authentication headers
	req.SetBasicAuth(username, password)

	// Send the request
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	// Read the response body into a string
	body, err := ioutil.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}

	// Print the response body
	return string(body), nil
}

func extractValue(data string, regex string) (string, error) {
	re := regexp.MustCompile(regex)
	match := re.FindStringSubmatch(data)

	if len(match) >= 2 {
		value := match[1]
		return value, nil
	} else {
		return "", errors.New("Value not found")
	}
}

func extractMeasurements(data string, measurementDefinitions []measurementDefinition) (map[string]float64, error) {
	result := make(map[string]float64)

	for _, definition := range measurementDefinitions {
		value, err := extractValue(data, definition.regex)
		if err != nil {
			return nil, errors.New("Could not extract value")
		}

		f, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil, errors.New("Could not parse measurement to float")
		}

		result[definition.key] = f
	}

	return result, nil
}

func getSunPowerEmoji(power float64) string {
	if power >= 600 {
		return "☀️"
	} else if power >= 400 {
		return "🌤️"
	} else if power >= 200 {
		return "⛅️"
	} else if power >= 100 {
		return "🌥️"
	} else if power >= 10 {
		return "☁️"
	} else {
		return "🌚"
	}
}

func macMenuBar() {
	for {
		measurements, err := getMeasurements(URL, USERNAME, PASSWORD)

		if err != nil {
			log.Println(err)
			continue
		}

		out := fmt.Sprintf(
			"%v %v W · %v kWh",
			getSunPowerEmoji(measurements["power_now_W"]),
			measurements["power_now_W"],
			measurements["energy_today_kWh"],
		)
		menuet.App().SetMenuState(&menuet.MenuState{
			Title: out,
		})

		menuet.App().Label = "Bla"

		time.Sleep(UPDATE_TIME)
	}
}

func getMeasurements(url string, username string, password string) (map[string]float64, error) {
	// Get contents of status site
	statusSite, err := fetchUrlWithBasicAuth(url, username, password)
	if err != nil {
		return nil, err
	}

	measurementDefinitions := []measurementDefinition{
		{"power_now_W", `var webdata_now_p = "([^"]+)";`},
		{"energy_today_kWh", `var webdata_today_e = "([^"]+)";`},
		{"energy_total_kWh", `var webdata_total_e = "([^"]+)";`},
	}

	return extractMeasurements(statusSite, measurementDefinitions)
}

func main() {
	go macMenuBar()
	menuet.App().RunApplication()

	// // Convert the list of structs to JSON
	// jsonData, err := json.Marshal(values)
	// if err != nil {
	// 	fmt.Println("Error:", err)
	// 	return
	// }

	// // Print the JSON data
	// fmt.Println(string(jsonData))
}
