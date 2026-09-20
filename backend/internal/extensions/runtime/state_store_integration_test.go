package runtime

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// These tests are opt-in because the normal unit-test suite must not require a
// running PostgreSQL instance. They exercise the same row-locking store used
// by the service when OPS_PLATFORM_TEST_DSN is provided.
func openExtensionIntegrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("OPS_PLATFORM_TEST_DSN")
	if dsn == "" {
		t.Skip("OPS_PLATFORM_TEST_DSN is not set")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open integration database: %v", err)
	}
	if !db.Migrator().HasTable(&models.ExtensionState{}) {
		t.Fatalf("extension_states table is missing")
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get integration database handle: %v", err)
	}
	if err := sqlDB.Ping(); err != nil {
		t.Fatalf("ping integration database: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return db
}

func TestPostgresStateStoreClaimIsAtomicAndPersistent(t *testing.T) {
	db := openExtensionIntegrationDB(t)
	store := NewPostgresStateStore(db)
	objectKey := "integration-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	key := extensions.StateKey{
		ExtensionKey: "test.extension.integration",
		RuleKey:      "claim-atomicity",
		ClusterID:    999999,
		ObjectType:   "test_object",
		ObjectKey:    objectKey,
	}
	t.Cleanup(func() {
		_ = db.Where("state_key = ?", canonicalStateKey(key)).Delete(&models.ExtensionState{}).Error
	})

	now := time.Date(2026, 9, 14, 4, 0, 0, 0, time.UTC)
	const workers = 12
	type claimResult struct {
		claim    extensions.NotificationClaim
		acquired bool
		err      error
	}
	results := make(chan claimResult, workers)
	var wait sync.WaitGroup
	for index := 0; index < workers; index++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			claim, acquired, err := store.ClaimNotification(context.Background(), key, extensions.NotificationClaimRequest{
				ClaimKey: "integration:" + objectKey,
				Now:      now,
				Lease:    time.Minute,
				Cooldown: time.Hour,
			})
			results <- claimResult{claim: claim, acquired: acquired, err: err}
		}()
	}
	wait.Wait()
	close(results)

	acquired := 0
	var winningClaim extensions.NotificationClaim
	for result := range results {
		if result.err != nil {
			t.Fatalf("concurrent claim failed: %v", result.err)
		}
		if result.acquired {
			acquired++
			winningClaim = result.claim
		}
	}
	if acquired != 1 {
		t.Fatalf("concurrent claim acquired by %d workers, want exactly 1", acquired)
	}

	if err := store.MarkNotificationSucceeded(context.Background(), key, winningClaim.ClaimID, 777, now); err != nil {
		t.Fatalf("mark notification succeeded: %v", err)
	}
	newStore := NewPostgresStateStore(db)
	record, found, err := newStore.Get(context.Background(), key)
	if err != nil || !found {
		t.Fatalf("state was not persisted: found=%v err=%v", found, err)
	}
	if record.LastNotificationAt == nil || fmt.Sprint(record.Data["last_delivery_id"]) != "777" {
		t.Fatalf("unexpected persisted notification state: %#v", record)
	}

	coolingClaim, coolingAcquired, err := newStore.ClaimNotification(context.Background(), key, extensions.NotificationClaimRequest{
		ClaimKey: "integration:" + objectKey,
		Now:      now.Add(30 * time.Minute),
		Lease:    time.Minute,
		Cooldown: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if coolingAcquired || coolingClaim.ClaimID != "" {
		t.Fatal("state store allowed a claim during cooldown")
	}

	claimAfterCooldown, acquiredAfterCooldown, err := newStore.ClaimNotification(context.Background(), key, extensions.NotificationClaimRequest{
		ClaimKey: "integration:" + objectKey,
		Now:      now.Add(time.Hour),
		Lease:    time.Minute,
		Cooldown: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !acquiredAfterCooldown || claimAfterCooldown.ClaimID == "" {
		t.Fatal("state store did not release the claim after cooldown")
	}
}

func TestPostgresStateStorePersistsRetryWindow(t *testing.T) {
	db := openExtensionIntegrationDB(t)
	store := NewPostgresStateStore(db)
	objectKey := "retry-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	key := extensions.StateKey{
		ExtensionKey: "test.extension.integration",
		RuleKey:      "retry-window",
		ClusterID:    999999,
		ObjectType:   "test_object",
		ObjectKey:    objectKey,
	}
	t.Cleanup(func() {
		_ = db.Where("state_key = ?", canonicalStateKey(key)).Delete(&models.ExtensionState{}).Error
	})

	now := time.Date(2026, 9, 14, 5, 0, 0, 0, time.UTC)
	claim, acquired, err := store.ClaimNotification(context.Background(), key, extensions.NotificationClaimRequest{
		ClaimKey: "integration:" + objectKey,
		Now:      now,
		Lease:    time.Minute,
	})
	if err != nil || !acquired {
		t.Fatalf("initial claim failed: acquired=%v err=%v", acquired, err)
	}
	retryAt := now.Add(15 * time.Minute)
	if err := store.MarkNotificationFailed(context.Background(), key, claim.ClaimID, retryAt, "temporary test failure"); err != nil {
		t.Fatal(err)
	}

	reloaded := NewPostgresStateStore(db)
	record, found, err := reloaded.Get(context.Background(), key)
	if err != nil || !found {
		t.Fatalf("retry state was not persisted: found=%v err=%v", found, err)
	}
	if record.NextRetryAt == nil || !record.NextRetryAt.Equal(retryAt) || record.LastError != "temporary test failure" {
		t.Fatalf("unexpected retry state: %#v", record)
	}
	if _, acquired, err := reloaded.ClaimNotification(context.Background(), key, extensions.NotificationClaimRequest{
		ClaimKey: "integration:" + objectKey,
		Now:      now.Add(5 * time.Minute),
		Lease:    time.Minute,
	}); err != nil || acquired {
		t.Fatalf("retry window was not enforced: acquired=%v err=%v", acquired, err)
	}
	if _, acquired, err := reloaded.ClaimNotification(context.Background(), key, extensions.NotificationClaimRequest{
		ClaimKey: "integration:" + objectKey,
		Now:      retryAt,
		Lease:    time.Minute,
	}); err != nil || !acquired {
		t.Fatalf("retry window did not expire: acquired=%v err=%v", acquired, err)
	}
}
