package automation

import (
	"os"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// This integration test is intentionally read-only. It verifies the real
// legacy entry point refuses to advance its cursor or start a workflow while
// Extension State owns Job Health during a cutover rehearsal.
func TestJobHealthTriggerIsFencedByExtensionOwner(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("OPS_PLATFORM_TEST_DSN"))
	if dsn == "" {
		t.Skip("OPS_PLATFORM_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open integration database: %v", err)
	}

	executor := NewExecutor(&Repository{db: db})
	started, err := executor.TriggerJobHealthEvents(200)
	if err != nil {
		t.Fatalf("legacy trigger fence returned an error: %v", err)
	}
	if started != 0 {
		t.Fatalf("legacy trigger started %d workflows while fenced", started)
	}
}
