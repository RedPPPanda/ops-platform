package jobmonitoring

import (
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFindMissingAccountingAlertJobIDsScopesClusterWindowAndRecords(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("OPS_PLATFORM_TEST_DSN"))
	if dsn == "" {
		t.Skip("OPS_PLATFORM_TEST_DSN is not set")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open isolated test database: %v", err)
	}
	schema := fmt.Sprintf("alert_accounting_candidate_test_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	testDB, err := gorm.Open(postgres.Open(accountingCandidateTestDSN(dsn, schema)), &gorm.Config{})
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
			t.Errorf("drop test schema: %v", err)
		}
	})
	for _, statement := range []string{
		`CREATE TABLE alert_event_histories (id bigserial PRIMARY KEY, cluster_id bigint NOT NULL, labels jsonb NOT NULL, action text NOT NULL, occurred_at timestamptz NOT NULL)`,
		`CREATE TABLE job_histories (id bigserial PRIMARY KEY, cluster_id bigint NOT NULL, job_id text NOT NULL)`,
		`CREATE TABLE job_currents (id bigserial PRIMARY KEY, cluster_id bigint NOT NULL, job_id text NOT NULL)`,
	} {
		if err := testDB.Exec(statement).Error; err != nil {
			t.Fatalf("create fixture table: %v", err)
		}
	}
	if err := testDB.AutoMigrate(&models.JobAccountingAlertRecoveryAttempt{}); err != nil {
		t.Fatalf("migrate recovery attempt table: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	rows := []struct {
		clusterID uint
		jobID     string
		action    string
		occurred  time.Time
	}{
		{1, "900_11", "firing", now.Add(-10 * time.Minute)},
		{1, "900_11", "refiring", now.Add(-time.Minute)},
		{1, "900_17", "firing", now.Add(-3 * time.Minute)},
		{1, "900_12", "firing", now.Add(-2 * time.Minute)},
		{1, "900_13", "firing", now.Add(-4 * time.Minute)},
		{1, "900_14", "firing", now.Add(-48 * time.Hour)},
		{2, "900_15", "firing", now.Add(-2 * time.Minute)},
		{1, "900_16", "resolved", now.Add(-2 * time.Minute)},
	}
	for _, row := range rows {
		if err := testDB.Exec(`INSERT INTO alert_event_histories (cluster_id, labels, action, occurred_at) VALUES (?, jsonb_build_object('job_id', ?::text), ?, ?)`, row.clusterID, row.jobID, row.action, row.occurred).Error; err != nil {
			t.Fatalf("insert alert candidate: %v", err)
		}
	}
	if err := testDB.Exec(`INSERT INTO job_currents (cluster_id, job_id) VALUES (1, '900_12')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := testDB.Exec(`INSERT INTO job_histories (cluster_id, job_id) VALUES (1, '900_13')`).Error; err != nil {
		t.Fatal(err)
	}

	repository := NewRepository(testDB)
	got, err := repository.FindMissingAccountingAlertJobIDs(1, now.Add(-24*time.Hour), now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("FindMissingAccountingAlertJobIDs() error = %v", err)
	}
	want := []string{"900_11", "900_17"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("candidate IDs = %#v, want %#v", got, want)
	}
	if err := repository.RecordAccountingAlertRecoveryAttempt(1, []string{"900_11"}, now); err != nil {
		t.Fatalf("record first recovery attempt: %v", err)
	}
	got, err = repository.FindMissingAccountingAlertJobIDs(1, now.Add(-24*time.Hour), now.Add(-time.Minute))
	if err != nil {
		t.Fatalf("FindMissingAccountingAlertJobIDs() with retry cooldown error = %v", err)
	}
	if !reflect.DeepEqual(got, []string{"900_17"}) {
		t.Fatalf("cooldown candidates = %#v, want only unattempted job 900_17", got)
	}
	if err := repository.RecordAccountingAlertRecoveryAttempt(1, []string{"900_11"}, now.Add(time.Minute)); err != nil {
		t.Fatalf("record second recovery attempt: %v", err)
	}
	var attempts int64
	if err := testDB.Table("job_accounting_alert_recovery_attempts").Where("cluster_id = ? AND job_id = ?", 1, "900_11").Count(&attempts).Error; err != nil {
		t.Fatal(err)
	}
	if attempts != 1 {
		t.Fatalf("recovery attempt rows = %d, want one idempotent row", attempts)
	}
	var attemptCount int64
	if err := testDB.Table("job_accounting_alert_recovery_attempts").Select("attempt_count").Where("cluster_id = ? AND job_id = ?", 1, "900_11").Scan(&attemptCount).Error; err != nil {
		t.Fatal(err)
	}
	if attemptCount != 2 {
		t.Fatalf("recovery attempt_count = %d, want 2 after upsert", attemptCount)
	}
}

func accountingCandidateTestDSN(dsn string, schema string) string {
	parsed, err := url.Parse(dsn)
	if err == nil && parsed.Scheme != "" {
		query := parsed.Query()
		query.Set("search_path", schema)
		parsed.RawQuery = query.Encode()
		return parsed.String()
	}
	return dsn + " search_path=" + schema
}
