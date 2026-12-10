// Command server runs Sugar Cubes. The same binary runs locally, in Docker,
// and on Vercel (Go framework preset picks up cmd/server/main.go).
package main

import (
	"log"
	"net/http"
	"os"

	"sugarcubes"
)

func main() {
	sugarcubes.LoadDotEnv(".env")
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	app, err := sugarcubes.New()
	if err != nil {
		// Don't crash: on Vercel a crash only shows FUNCTION_INVOCATION_FAILED.
		// Serve the reason instead (it never includes secret values).
		log.Println("startup failed:", err)
		log.Fatal(http.ListenAndServe(":"+port, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "Sugar Cubes can't start: "+err.Error(), http.StatusServiceUnavailable)
		})))
	}
	log.Println("sugarcubes listening on :" + port)
	log.Fatal(app.Listen(":" + port))
}
