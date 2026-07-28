// Package main provides a macOS menu bar application for monitoring solar power.
// It displays values either scraped from an inverter's status page or read from
// Home Assistant, and offers a setup wizard that writes the configuration.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/menubar"
	"go.domanski.cloud/solarmac/internal/setup"

	"github.com/caseymrm/menuet/v2"
)

// Exit codes: 0 success, 1 usage error, 2 failure while carrying out a command.
const (
	exitOK    = 0
	exitUsage = 1
	exitError = 2
)

// main dispatches the command line and either runs a subcommand or the menu bar.
func main() {
	code, runMenuBar := dispatch(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	if runMenuBar {
		startMenuBar()
		return
	}

	os.Exit(code)
}

// dispatch interprets the command line. It reports the exit code and whether the menu
// bar should start, which keeps command handling testable without AppKit.
func dispatch(args []string, stdin io.Reader, stdout, stderr io.Writer) (int, bool) {
	if len(args) == 0 {
		return exitOK, true
	}

	switch args[0] {
	case "setup":
		return runSetup(args[1:], stdin, stdout, stderr), false

	case "help", "-h", "--help":
		usage(stdout)
		return exitOK, false

	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n", args[0])
		usage(stderr)
		return exitUsage, false
	}
}

// runSetup parses the flags of the setup subcommand and runs the wizard.
func runSetup(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("setup", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var (
		output = flags.String("o", "", "write the configuration to this path")
		force  = flags.Bool("force", false, "overwrite an existing configuration")
		print  = flags.Bool("print", false, "print the configuration instead of writing it")
	)

	if err := flags.Parse(args); err != nil {
		return exitUsage
	}

	err := setup.Run(context.Background(), setup.Options{
		In:         stdin,
		Out:        stdout,
		ConfigPath: *output,
		Force:      *force,
		Print:      *print,
	})
	if err != nil {
		fmt.Fprintf(stderr, "setup: %v\n", err)
		return exitError
	}

	return exitOK
}

// usage describes the command line.
func usage(w io.Writer) {
	fmt.Fprint(w, `solarmac — solar power in the macOS menu bar

Usage:
  solarmac                 run the menu bar application
  solarmac setup [flags]   configure interactively
  solarmac help            show this text

Setup flags:
  -o <path>   write the configuration to this path
  -force      overwrite an existing configuration
  -print      print the configuration instead of writing it

Configuration is read from ./config.yaml, then $XDG_CONFIG_HOME/solarmac/config.yaml
(usually ~/.config/solarmac/config.yaml), then the deprecated ~/.solarmac/config.yaml.
`)
}

// describeSource names the active source for the startup log. The refresh interval is
// only mentioned where it applies: a websocket subscription is not paced by it, and
// printing it there would suggest a delay that does not exist.
func describeSource(cfg *config.Config) string {
	if cfg.UsesHomeAssistant() {
		ha := cfg.HomeAssistant
		if ha.Transport == config.TransportREST {
			return fmt.Sprintf("home assistant at %s, polled every %v", ha.URL, cfg.UpdateTimeSec)
		}

		return fmt.Sprintf("home assistant at %s, live over websocket", ha.URL)
	}

	return fmt.Sprintf("status page %s, polled every %v", cfg.Scrape.URL, cfg.UpdateTimeSec)
}

// startMenuBar loads the configuration and runs the menu bar until the app quits.
func startMenuBar() {
	log.Println("Starting solarmac ...")

	cfg, err := config.Load()
	if err != nil {
		log.Fatalln(err)
	}

	log.Printf("Configuration: %s", cfg.Path)
	if cfg.FromLegacyPath() {
		if current, err := config.ConfigDir(); err == nil {
			log.Printf("Note: ~/.solarmac is deprecated, move the configuration to %s", current)
		}
	}

	log.Printf("Source: %s", describeSource(cfg))

	ctx := context.Background()
	go menubar.MacMenuBar(ctx, cfg)
	menuet.App().RunApplication()
}
