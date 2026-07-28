// Package main provides a macOS menu bar application for monitoring solar panel power generation.
// It displays real-time power output and daily energy production from a solar inverter.
package main

import (
	"context"
	"log"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/menubar"

	"github.com/caseymrm/menuet/v2"
)

// main initializes the application, loads configuration, and starts the menu bar monitor.
func main() {
	log.Println("Starting solarmac ...")

	cfg, err := config.Load()

	if err != nil {
		log.Fatalln(err)
	}

	log.Printf("Monitoring solar inverter at: %s", cfg.URL)
	log.Printf("Update interval: %v", cfg.UpdateTimeSec)

	ctx := context.Background()
	go menubar.MacMenuBar(ctx, cfg)
	menuet.App().RunApplication()
}
