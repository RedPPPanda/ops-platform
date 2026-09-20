// Package app owns the process-level dependency graph.
//
// New business modules should receive Dependencies (or the smallest subset they
// need) explicitly instead of reading database package globals. The globals are
// retained while existing modules are migrated incrementally.
package app

import (
	"fmt"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/database"
)

// Dependencies contains long-lived infrastructure shared by application
// modules. Keep request-scoped values (user, permissions, trace IDs) out of it.
type Dependencies struct {
	Config *config.Config
	DB     *gorm.DB
	Redis  *redis.Client
}

// Initialize creates infrastructure and returns the explicit dependency graph.
// database package globals are populated as a compatibility bridge for modules
// that have not yet moved to constructor injection.
func Initialize(cfg *config.Config) (*Dependencies, error) {
	if err := database.InitPostgres(cfg); err != nil {
		return nil, fmt.Errorf("init postgres: %w", err)
	}
	if err := database.InitRedis(cfg); err != nil {
		return nil, fmt.Errorf("init redis: %w", err)
	}

	return &Dependencies{
		Config: cfg,
		DB:     database.DB,
		Redis:  database.RDB,
	}, nil
}
