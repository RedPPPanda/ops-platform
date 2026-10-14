package api

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/database"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAlertUserCoverageReasonsAnalysisWithPostgresRecoveryEvidence(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("OPS_PLATFORM_TEST_DSN"))
	if dsn == "" {
		t.Skip("OPS_PLATFORM_TEST_DSN is not set")
	}

	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open isolated test database: %v", err)
	}
	schema := fmt.Sprintf("analysis_coverage_test_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create isolated test schema: %v", err)
	}
	testDB, err := gorm.Open(postgres.Open(analysisCoverageTestDSN(dsn, schema)), &gorm.Config{})
	if err != nil {
		_ = admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error
		t.Fatalf("open schema-scoped test database: %v", err)
	}
	sqlDB, err := testDB.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Errorf("drop isolated test schema: %v", err)
		}
	})

	for _, statement := range []string{
		`CREATE TABLE alert_event_histories (id bigserial PRIMARY KEY, cluster_id bigint NOT NULL, labels jsonb NOT NULL, action text NOT NULL, occurred_at timestamptz NOT NULL)`,
		`CREATE TABLE job_currents (cluster_id bigint NOT NULL, job_id text NOT NULL, "user" text, labels jsonb, values jsonb, first_observed_at timestamptz, created_at timestamptz, last_seen_at timestamptz)`,
		`CREATE TABLE job_histories (cluster_id bigint NOT NULL, job_id text NOT NULL, "user" text, labels jsonb, values jsonb, first_observed_at timestamptz, created_at timestamptz, end_observed_at timestamptz)`,
		`CREATE TABLE job_history_samples (cluster_id bigint NOT NULL, job_id text NOT NULL)`,
		`CREATE TABLE job_node_history_samples (cluster_id bigint NOT NULL, job_id text NOT NULL)`,
		`CREATE TABLE job_events (cluster_id bigint NOT NULL, job_id text NOT NULL)`,
		`CREATE TABLE job_accounting_alert_recovery_attempts (cluster_id bigint NOT NULL, job_id text NOT NULL, last_attempt_at timestamptz NOT NULL, attempt_count bigint NOT NULL DEFAULT 1, created_at timestamptz, updated_at timestamptz, PRIMARY KEY (cluster_id, job_id))`,
	} {
		if err := testDB.Exec(statement).Error; err != nil {
			t.Fatalf("create fixture table: %v", err)
		}
	}

	now := time.Now().UTC().Truncate(time.Second)
	for _, jobID := range []string{"recovery-attempted", "no-recovery-evidence"} {
		if err := testDB.Exec(`INSERT INTO alert_event_histories (cluster_id, labels, action, occurred_at) VALUES (?, jsonb_build_object('job_id', ?::text, 'user', 'fixture-user'), 'firing', ?)`, 7, jobID, now).Error; err != nil {
			t.Fatalf("insert fixture alert %s: %v", jobID, err)
		}
	}
	if err := testDB.Exec(`INSERT INTO job_accounting_alert_recovery_attempts (cluster_id, job_id, last_attempt_at) VALUES (?, ?, ?)`, 7, "recovery-attempted", now).Error; err != nil {
		t.Fatalf("insert recovery attempt fixture: %v", err)
	}

	previousDB := database.DB
	database.DB = testDB
	t.Cleanup(func() { database.DB = previousDB })
	from, to := now.Add(-24*time.Hour), now.Add(time.Second)
	result := runAlertUserCoverageReasonsAnalysis(context.Background(), AnalysisPanelConfig{Key: "user_coverage_reasons", Dataset: "alert_user_coverage_reasons"}, 7, from, to)
	if result.Status != "normal" {
		t.Fatalf("coverage analysis status = %q, message = %q", result.Status, result.Message)
	}
	got := map[string]float64{}
	for _, row := range result.Rows {
		if row.Value != nil {
			got[row.Label] = *row.Value
		}
	}
	if got["accounting_recovery_no_persistable_record"] != 1 {
		t.Fatalf("accounting recovery reason count = %v, want 1; all reasons: %#v", got["accounting_recovery_no_persistable_record"], got)
	}
	if got["no_retained_record_unknown"] != 1 {
		t.Fatalf("unknown reason count = %v, want 1; all reasons: %#v", got["no_retained_record_unknown"], got)
	}
}

func analysisCoverageTestDSN(dsn, schema string) string {
	parsed, err := url.Parse(dsn)
	if err == nil && parsed.Scheme != "" {
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		return parsed.String()
	}
	return dsn + " search_path=" + schema
}
