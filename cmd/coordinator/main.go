package main

import (
	"log"
	"net/http"

	"github.com/jyotir07/pingr/internal/config"
	"github.com/jyotir07/pingr/internal/coordinator"
)

func main() {
	cfg := config.Load()

	log.Printf("coordinator listening on :%s (%s)", cfg.Port, cfg.Env)
	if err := coordinator.New(cfg).ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
