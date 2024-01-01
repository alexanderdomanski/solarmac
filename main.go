package main

import (
	"log"
	"solarmac/config"
	"solarmac/menubar"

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

	// // Convert the list of structs to JSON
	// jsonData, err := json.Marshal(values)
	// if err != nil {
	// 	fmt.Println("Error:", err)
	// 	return
	// }

	// // Print the JSON data
	// fmt.Println(string(jsonData))
}
