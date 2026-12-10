// Command server runs Sugar Cubes as a normal long-running server
// (local development, Docker, Render, Fly…).
package main

import (
	"log"
	"os"

	"sugarcubes"
)

func main() {
	sugarcubes.LoadDotEnv(".env")
	app, err := sugarcubes.New()
	if err != nil {
		log.Fatal(err)
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	log.Println("sugarcubes listening on :" + port)
	log.Fatal(app.Listen(":" + port))
}
