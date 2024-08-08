package main

import (
	"log"

	"go.domanski.cloud/solarmac/internal/config"
	"go.domanski.cloud/solarmac/internal/menubar"

	"github.com/caseymrm/menuet"
)

func main() {
	log.Println("Starting solarmac ...")

	cfg, err := config.Load()

	if err != nil {
		log.Fatalln(err)
	}

	go menubar.MacMenuBar(cfg)
	menuet.App().RunApplication()
}
