package main

import (
	"log"
	"net/http"

	"github.com/jyotir07/pingr/internal/config"
	"github.com/jyotir07/pingr/internal/coordinator"
)

func main() {
	cfg := config.Load()

	s, err := coordinator.New(cfg)
	if err != nil {
		log.Fatalf("start coordinator: %v", err)
	}
	defer s.Close()

	log.Printf("coordinator listening on :%s (%s)", cfg.Port, cfg.Env)
	if err := s.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
