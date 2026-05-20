package main

import (
	"context"
	"log"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobs"
	"ops-platform/backend/internal/router"
)

func main() {
	cfg := config.Load()

	if err := database.InitPostgres(cfg); err != nil {
		log.Fatalf("init postgres failed: %v", err)
	}

	if err := database.InitRedis(cfg); err != nil {
		log.Fatalf("init redis failed: %v", err)
	}

	if err := jobs.EnsureDefaultTasks(); err != nil {
		log.Fatalf("seed scheduled tasks failed: %v", err)
	}
	go jobs.StartScheduler(context.Background())

	r := router.SetupRouter()

	log.Printf("ops-platform backend running on %s", cfg.ServerAddr)

	if err := r.Run(cfg.ServerAddr); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
