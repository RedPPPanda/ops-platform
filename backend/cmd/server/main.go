package main

import (
	"context"
	"log"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/app"
	"ops-platform/backend/internal/automation"
	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/dataarchive"
	"ops-platform/backend/internal/jobs"
	"ops-platform/backend/internal/router"
)

func main() {
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	dependencies, err := app.Initialize(cfg)
	if err != nil {
		log.Fatalf("initialize application dependencies failed: %v", err)
	}

	jobs.ConfigureJobMonitoringRunner(api.NewJobMonitoringRunner())
	go jobs.StartScheduler(context.Background())
	go dataarchive.Start(context.Background())
	go automation.StartWorker(context.Background(), automation.NewExecutor(automation.NewRepository(dependencies.DB), api.NewAutomationIntegration(dependencies.DB)))

	r := router.SetupRouter(dependencies)
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		log.Fatalf("configure trusted proxies failed: %v", err)
	}

	log.Printf("ops-platform backend running on %s", cfg.ServerAddr)

	if err := r.Run(cfg.ServerAddr); err != nil {
		log.Fatalf("server failed: %v", err)
	}
}
