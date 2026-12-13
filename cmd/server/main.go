// Command server runs Sugar Cubes. The same binary runs locally, in Docker,
// and on Vercel (Go framework preset picks up cmd/server/main.go).
package main

import (
	"context"
	"io"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"sugarcubes"
)

func main() {
	sugarcubes.LoadDotEnv(".env")
	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}
	for {
		app, err := sugarcubes.New()
		if err == nil {
			log.Println("sugarcubes listening on :" + port)
			log.Fatal(app.Listen(":" + port))
		}
		log.Println("startup failed:", err)
		apologise(port)
	}
}

// apologise answers the waiting visitor with a page that reloads itself, then
// returns so startup is tried again. The reason is only in the log.
func apologise(port string) {
	served := make(chan struct{})
	var once sync.Once
	srv := &http.Server{Addr: ":" + port, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Retry-After", "5")
		w.WriteHeader(http.StatusServiceUnavailable)
		io.WriteString(w, `<!doctype html><meta name="viewport" content="width=device-width"><meta http-equiv="refresh" content="5"><title>Sugar Cubes</title><body style="font:20px/1.5 Georgia,serif;text-align:center;padding:30vh 24px"><p>One moment, your letter is on its way…</p>`)
		once.Do(func() { close(served) })
	})}
	go func() {
		<-served
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(ctx)
	}()
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond) // let the last answer finish
}
