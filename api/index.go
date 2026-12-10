// Package handler is the Vercel entry point: every request is rewritten here
// (see vercel.json) and handed to the same Fiber app the local server runs.
package handler

import (
	"net/http"
	"sync"

	"github.com/gofiber/fiber/v2/middleware/adaptor"

	"sugarcubes"
)

var (
	once    sync.Once
	handler http.Handler
	initErr error
)

func Handler(w http.ResponseWriter, r *http.Request) {
	once.Do(func() {
		app, err := sugarcubes.New()
		if err != nil {
			initErr = err
			return
		}
		handler = adaptor.FiberApp(app)
	})
	if initErr != nil {
		http.Error(w, "Server isn't configured: "+initErr.Error(), http.StatusInternalServerError)
		return
	}
	handler.ServeHTTP(w, r)
}
