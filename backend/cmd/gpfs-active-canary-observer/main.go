package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	gpfsExtensionKey = "gpfs-storage-quota"
	gpfsTaskKey      = "storage_quota_alert"
	oomTaskKey       = "slurm_oom_risk_alert"
	preSendPhase     = "pre_send"
	targetCycles     = 3
)

type observerState struct {
	Version                int           `json:"version"`
	ExtensionKey           string        `json:"extension_key"`
	TargetCycles           int           `json:"target_cycles"`
	Status                 string        `json:"status"`
	StartedAt              time.Time     `json:"started_at"`
	BaselineSet            bool          `json:"baseline_set"`
	BaselineRunCount       int64         `json:"baseline_run_count"`
	BaselineFinishedAt     *time.Time    `json:"baseline_finished_at,omitempty"`
	LastObservedRunCount   int64         `json:"last_observed_run_count"`
	LastObservedFinishedAt *time.Time    `json:"last_observed_finished_at,omitempty"`
	LastStateSnapshot      stateSnapshot `json:"last_state_snapshot"`
	Cycles                 []cycleRecord `json:"cycles"`
	Blockers               []string      `json:"blockers,omitempty"`
	CompletedAt            *time.Time    `json:"completed_at,omitempty"`
	LastUpdatedAt          time.Time     `json:"last_updated_at"`
}

type taskSnapshot struct {
	Key            string
	Mode           string
	Status         string
	Enabled        bool
	RunCount       int64
	FailCount      int64
	LastStartedAt  *time.Time
	LastFinishedAt *time.Time
	LastDurationMS int64
	LastMessage    string
	LastError      string
	LastDetails    models.JSONB
}

type cycleRecord struct {
	RunCount                 int64                   `json:"run_count"`
	StartTime                *time.Time              `json:"start_time,omitempty"`
	EndTime                  *time.Time              `json:"end_time,omitempty"`
	ExecutionMode            string                  `json:"execution_mode"`
	TaskStatus               string                  `json:"task_status"`
	TaskResult               string                  `json:"task_result"`
	TaskMessage              string                  `json:"task_message,omitempty"`
	TaskError                string                  `json:"task_error,omitempty"`
	MissedRunCount           int64                   `json:"missed_run_count,omitempty"`
	ObservationCount         int64                   `json:"observation_count"`
	FindingCount             int64                   `json:"finding_count"`
	QuotaScopeFileset        map[string][]quotaScope `json:"quota_scope_fileset"`
	RuleMismatch             int64                   `json:"rule_mismatch"`
	StateMismatch            int64                   `json:"state_mismatch"`
	CooldownMismatch         int64                   `json:"cooldown_mismatch"`
	NotificationPlanMismatch int64                   `json:"notification_plan_mismatch"`
	MismatchCounts           map[string]int64        `json:"mismatch_counts"`
	PartialData              int64                   `json:"partial_data"`
	QueryFailure             int64                   `json:"query_failure"`
	ShadowError              int64                   `json:"shadow_error"`
	LegacyError              int64                   `json:"legacy_error"`
	NotificationSuccess      int64                   `json:"notification_success"`
	NotificationFailure      int64                   `json:"notification_failure"`
	PreparationFailure       int64                   `json:"preparation_failure"`
	SenderFailure            int64                   `json:"sender_failure"`
	PendingRetry             int64                   `json:"pending_retry"`
	PendingClaim             int64                   `json:"pending_claim"`
	DuplicateFingerprint     int64                   `json:"duplicate_fingerprint"`
	FingerprintDiscontinuity int64                   `json:"fingerprint_discontinuity"`
	StateBefore              stateSnapshot           `json:"state_before"`
	StateAfter               stateSnapshot           `json:"state_after"`
	StateCountChange         int64                   `json:"state_count_change"`
	FiringStateCountChange   int64                   `json:"firing_state_count_change"`
	StateAnomalies           []string                `json:"state_anomalies,omitempty"`
	LastNotificationAt       *time.Time              `json:"last_notification_at,omitempty"`
	NextRetryAt              *time.Time              `json:"next_retry_at,omitempty"`
	OOMActiveHealth          oomHealth               `json:"oom_active_health"`
	Status                   string                  `json:"status"`
	Reasons                  []string                `json:"reasons,omitempty"`
}

type quotaScope struct {
	ClusterID  uint   `json:"cluster_id"`
	Filesystem string `json:"filesystem"`
	QuotaScope string `json:"quota_scope"`
	Fileset    string `json:"fileset"`
}

type stateSnapshot struct {
	CapturedAt         time.Time  `json:"captured_at"`
	Count              int64      `json:"count"`
	FiringCount        int64      `json:"firing_count"`
	PendingClaimCount  int64      `json:"pending_claim_count"`
	PendingRetryCount  int64      `json:"pending_retry_count"`
	LastNotificationAt *time.Time `json:"last_notification_at,omitempty"`
	NextRetryAt        *time.Time `json:"next_retry_at,omitempty"`
}

type oomHealth struct {
	Mode           string `json:"mode"`
	Status         string `json:"status"`
	RunCount       int64  `json:"run_count"`
	LastError      string `json:"last_error,omitempty"`
	LastDetailMode string `json:"last_detail_mode,omitempty"`
}

type shadowSummary struct {
	MismatchCounts map[string]int64
	PartialData    int64
	QueryFailure   int64
	ShadowError    int64
	LegacyError    int64
	Rows           int
}

type observer struct {
	db         *gorm.DB
	outputPath string
	logPath    string
	poll       time.Duration
	state      observerState
	logger     *log.Logger
}

func main() {
	outputDefault := filepath.Join("..", "var", "validation", "gpfs-active-canary.json")
	logDefault := filepath.Join("..", "var", "validation", "gpfs-active-canary.log")
	outputPath := flag.String("output", outputDefault, "observer state and final summary JSON")
	logPath := flag.String("log", logDefault, "observer log file")
	pollSeconds := flag.Int("poll-seconds", 30, "poll interval")
	flag.Parse()

	if *pollSeconds < 5 {
		*pollSeconds = 5
	}

	logFile, err := openLog(*logPath)
	if err != nil {
		log.Fatalf("open observer log: %v", err)
	}
	defer logFile.Close()
	logger := log.New(logFile, "", log.LstdFlags|log.LUTC)

	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		logger.Fatalf("load platform configuration: %v", err)
	}
	db, err := gorm.Open(postgres.Open(cfg.PostgresDSN), &gorm.Config{})
	if err != nil {
		logger.Fatalf("open read-only observer database connection: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		logger.Fatalf("get observer database handle: %v", err)
	}
	defer sqlDB.Close()
	sqlDB.SetMaxOpenConns(2)
	sqlDB.SetMaxIdleConns(1)

	o := &observer{
		db:         db,
		outputPath: *outputPath,
		logPath:    *logPath,
		poll:       time.Duration(*pollSeconds) * time.Second,
		logger:     logger,
	}
	if err := o.loadState(); err != nil {
		logger.Fatalf("load observer state: %v", err)
	}
	logger.Printf("GPFS_ACTIVE_CANARY_OBSERVER_STARTED output=%s target_cycles=%d status=%s", o.outputPath, targetCycles, o.state.Status)

	if err := o.run(); err != nil {
		logger.Printf("GPFS_ACTIVE_CANARY_OBSERVER_FAILED error=%v", err)
		_ = o.persistState()
		os.Exit(1)
	}
	logger.Printf("GPFS_ACTIVE_CANARY_OBSERVER_STOPPED status=%s cycles=%d", o.state.Status, len(o.state.Cycles))
}

func (o *observer) run() error {
	for {
		task, err := o.readTask(gpfsTaskKey)
		if err != nil {
			o.logger.Printf("GPFS_ACTIVE_CANARY_OBSERVER_READ_ERROR task=%s error=%v", gpfsTaskKey, err)
			time.Sleep(o.poll)
			continue
		}

		if o.state.Status == "completed" || o.state.Status == "blocked" {
			return nil
		}
		if !o.state.BaselineSet {
			o.state.BaselineSet = true
			o.state.BaselineRunCount = task.RunCount
			o.state.BaselineFinishedAt = task.LastFinishedAt
			o.state.LastObservedRunCount = task.RunCount
			o.state.LastObservedFinishedAt = task.LastFinishedAt
			if task.Mode == "active" {
				o.state.Status = "observing"
			} else {
				o.state.Status = "waiting_for_active"
			}
			if err := o.persistState(); err != nil {
				return err
			}
			o.logger.Printf("GPFS_ACTIVE_CANARY_BASELINE run_count=%d mode=%s status=%s", task.RunCount, task.Mode, o.state.Status)
		}

		if task.Mode != "active" {
			if len(o.state.Cycles) > 0 && o.state.Status == "observing" {
				o.block("GPFS execution mode changed to " + task.Mode + " before three active cycles completed")
				return nil
			}
			if o.state.Status != "waiting_for_active" {
				o.state.Status = "waiting_for_active"
				if err := o.persistState(); err != nil {
					return err
				}
			}
			time.Sleep(o.poll)
			continue
		}
		o.state.Status = "observing"

		if task.RunCount <= o.state.LastObservedRunCount || task.LastFinishedAt == nil || task.LastStartedAt == nil || task.LastFinishedAt.Before(*task.LastStartedAt) {
			if err := o.persistState(); err != nil {
				return err
			}
			time.Sleep(o.poll)
			continue
		}

		missedRunCount := task.RunCount - o.state.LastObservedRunCount - 1
		cycle, err := o.collectCycle(task, missedRunCount)
		if err != nil {
			return err
		}
		o.state.Cycles = append(o.state.Cycles, cycle)
		o.state.LastObservedRunCount = task.RunCount
		o.state.LastObservedFinishedAt = task.LastFinishedAt
		o.state.LastStateSnapshot = cycle.StateAfter
		o.state.LastUpdatedAt = time.Now().UTC()
		if cycle.Status != "PASS" {
			o.state.Blockers = appendUnique(o.state.Blockers, cycle.Reasons...)
		}
		if err := o.persistState(); err != nil {
			return err
		}
		o.logger.Printf("GPFS_ACTIVE_CANARY_CYCLE run_count=%d status=%s mode=%s findings=%d rule_mismatch=%d state_mismatch=%d cooldown_mismatch=%d notification_plan_mismatch=%d partial=%d query_failure=%d notification_success=%d notification_failure=%d", cycle.RunCount, cycle.Status, cycle.ExecutionMode, cycle.FindingCount, cycle.RuleMismatch, cycle.StateMismatch, cycle.CooldownMismatch, cycle.NotificationPlanMismatch, cycle.PartialData, cycle.QueryFailure, cycle.NotificationSuccess, cycle.NotificationFailure)

		if len(o.state.Cycles) >= targetCycles {
			now := time.Now().UTC()
			o.state.CompletedAt = &now
			if len(o.state.Blockers) > 0 {
				o.state.Status = "blocked"
			} else {
				o.state.Status = "completed"
			}
			return o.persistState()
		}
		time.Sleep(o.poll)
	}
}

func (o *observer) collectCycle(task taskSnapshot, missedRunCount int64) (cycleRecord, error) {
	cycle := cycleRecord{
		RunCount:          task.RunCount,
		StartTime:         task.LastStartedAt,
		EndTime:           task.LastFinishedAt,
		ExecutionMode:     task.Mode,
		TaskStatus:        task.Status,
		TaskResult:        task.Status,
		TaskMessage:       task.LastMessage,
		TaskError:         task.LastError,
		MissedRunCount:    missedRunCount,
		MismatchCounts:    map[string]int64{},
		QuotaScopeFileset: map[string][]quotaScope{},
		Status:            "PASS",
	}
	if missedRunCount > 0 {
		cycle.addReason(fmt.Sprintf("observer missed %d completed task execution(s)", missedRunCount))
	}
	if task.Mode != "active" {
		cycle.addReason("task execution mode was not active")
	}
	if task.Status != "success" {
		cycle.addReason("task status was " + task.Status)
	}
	if strings.TrimSpace(task.LastError) != "" {
		cycle.addReason("task error: " + task.LastError)
	}

	shadow, err := o.readShadowSummary(task.LastStartedAt, task.LastFinishedAt)
	if err != nil {
		return cycle, err
	}
	cycle.MismatchCounts = shadow.MismatchCounts
	cycle.RuleMismatch = shadow.MismatchCounts["RULE_RESULT_MISMATCH"]
	cycle.StateMismatch = shadow.MismatchCounts["STATE_TRANSITION_MISMATCH"]
	cycle.CooldownMismatch = shadow.MismatchCounts["COOLDOWN_MISMATCH"]
	for _, key := range []string{"OBJECT_SET_MISMATCH", "GROUPING_MISMATCH", "RECIPIENT_MISMATCH", "TEMPLATE_MISMATCH", "SUPPRESSION_MISMATCH", "DEDUP_MISMATCH"} {
		cycle.NotificationPlanMismatch += shadow.MismatchCounts[key]
	}
	cycle.PartialData = shadow.PartialData
	cycle.QueryFailure = shadow.QueryFailure
	cycle.ShadowError = shadow.ShadowError
	cycle.LegacyError = shadow.LegacyError
	if shadow.Rows == 0 {
		cycle.addReason("no pre_send shadow validation row matched this task execution")
	}
	if cycle.RuleMismatch > 0 || cycle.StateMismatch > 0 || cycle.CooldownMismatch > 0 || cycle.NotificationPlanMismatch > 0 {
		cycle.addReason("shadow mismatch detected")
	}
	if cycle.PartialData > 0 || cycle.QueryFailure > 0 || cycle.ShadowError > 0 || cycle.LegacyError > 0 {
		cycle.addReason("shadow data or evaluation error detected")
	}

	details := task.LastDetails
	shadowDetails := jsonObject(details["shadow"])
	shadowStats := jsonObject(shadowDetails["stats"])
	cycle.ObservationCount = jsonInt(shadowStats["observations"])
	cycle.FindingCount = jsonInt(details["findings"])
	if cycle.FindingCount == 0 {
		cycle.FindingCount = jsonInt(shadowStats["rule_matches"])
	}

	outcomes, err := o.readNotificationOutcomes(task.LastStartedAt, task.LastFinishedAt)
	if err != nil {
		return cycle, err
	}
	historyOutcomes, err := o.allNotificationOutcomes(time.Now().UTC())
	if err != nil {
		return cycle, err
	}
	cycle.NotificationSuccess, cycle.NotificationFailure, cycle.PreparationFailure, cycle.SenderFailure = outcomeCounts(outcomes)
	cycle.DuplicateFingerprint = duplicateSuccessfulFingerprints(outcomes, historyOutcomes)
	cycle.FingerprintDiscontinuity = fingerprintDiscontinuities(outcomes, historyOutcomes)
	if cycle.PreparationFailure > 0 || cycle.SenderFailure > 0 || cycle.NotificationFailure > 0 {
		cycle.addReason("notification preparation or sender failure detected")
	}
	if cycle.DuplicateFingerprint > 0 {
		cycle.addReason("duplicate successful notification fingerprint detected")
	}
	if cycle.FingerprintDiscontinuity > 0 {
		cycle.addReason("notification fingerprint discontinuity detected")
	}

	rows, err := o.readExtensionStates()
	if err != nil {
		return cycle, err
	}
	cycle.StateBefore = o.state.LastStateSnapshot
	if cycle.StateBefore.CapturedAt.IsZero() {
		cycle.StateBefore = summarizeStates(rows, task.LastStartedAtOrNow())
	}
	cycle.StateAfter = summarizeStates(rows, task.LastFinishedAtOrNow())
	cycle.StateCountChange = cycle.StateAfter.Count - cycle.StateBefore.Count
	cycle.FiringStateCountChange = cycle.StateAfter.FiringCount - cycle.StateBefore.FiringCount
	cycle.PendingRetry = cycle.StateAfter.PendingRetryCount
	cycle.PendingClaim = cycle.StateAfter.PendingClaimCount
	cycle.LastNotificationAt = cycle.StateAfter.LastNotificationAt
	cycle.NextRetryAt = cycle.StateAfter.NextRetryAt
	cycle.StateAnomalies = stateAnomalies(rows, task.LastFinishedAtOrNow())
	if len(cycle.StateAnomalies) > 0 {
		cycle.addReason("extension state anomaly detected")
	}
	cycle.QuotaScopeFileset = quotaScopeSummary(rows)

	oom, err := o.readTask(oomTaskKey)
	if err != nil {
		return cycle, err
	}
	cycle.OOMActiveHealth = oomHealth{
		Mode:           oom.Mode,
		Status:         oom.Status,
		RunCount:       oom.RunCount,
		LastError:      oom.LastError,
		LastDetailMode: jsonString(jsonObject(oom.LastDetails)["execution_mode"]),
	}
	if oom.Mode != "active" || oom.Status != "success" || cycle.OOMActiveHealth.LastDetailMode != "active" || strings.TrimSpace(oom.LastError) != "" {
		cycle.addReason("OOM active health is not clean")
	}

	return cycle, nil
}

func (cycle *cycleRecord) addReason(reason string) {
	if strings.TrimSpace(reason) == "" {
		return
	}
	cycle.Reasons = appendUnique(cycle.Reasons, reason)
	cycle.Status = "BLOCKED"
}

func (o *observer) readTask(key string) (taskSnapshot, error) {
	var row models.ScheduledTaskState
	if err := o.db.Where("key = ?", key).First(&row).Error; err != nil {
		return taskSnapshot{}, err
	}
	mode, err := o.readTaskMode(key)
	if err != nil {
		return taskSnapshot{}, err
	}
	return taskSnapshot{
		Key:            key,
		Mode:           mode,
		Status:         row.Status,
		Enabled:        true,
		RunCount:       row.RunCount,
		FailCount:      row.FailCount,
		LastStartedAt:  row.LastStartedAt,
		LastFinishedAt: row.LastFinishedAt,
		LastDurationMS: row.LastDurationMS,
		LastMessage:    row.LastMessage,
		LastError:      row.LastError,
		LastDetails:    row.LastDetails,
	}, nil
}

func (o *observer) readTaskMode(key string) (string, error) {
	dir, err := config.ResolveConfigDir("scheduled-tasks")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, key+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var task struct {
		Type   string         `json:"type"`
		Config map[string]any `json:"config"`
	}
	if err := json.Unmarshal(data, &task); err != nil {
		return "", err
	}
	if task.Type != "extension_evaluation" {
		return "", fmt.Errorf("%s is not an extension_evaluation task", key)
	}
	mode := strings.TrimSpace(jsonString(task.Config["execution_mode"]))
	if mode == "" {
		mode = "legacy"
	}
	return mode, nil
}

func (o *observer) readShadowSummary(start, end *time.Time) (shadowSummary, error) {
	result := shadowSummary{MismatchCounts: map[string]int64{}}
	if start == nil || end == nil {
		return result, nil
	}
	from := start.UTC().Add(-5 * time.Second)
	to := end.UTC().Add(5 * time.Second)
	var rows []models.ExtensionShadowValidation
	err := o.db.Where("extension_key = ? AND comparison_phase = ? AND compared_at >= ? AND compared_at <= ?", gpfsExtensionKey, preSendPhase, from, to).
		Order("compared_at ASC, id ASC").Find(&rows).Error
	if err != nil {
		return result, err
	}
	result.Rows = len(rows)
	for _, row := range rows {
		result.PartialData += row.PartialDataCount
		result.QueryFailure += row.QueryFailureCount
		result.ShadowError += row.ShadowErrorCount
		result.LegacyError += row.LegacyErrorCount
		mergeIntMap(result.MismatchCounts, row.MismatchCounts)
	}
	return result, nil
}

func (o *observer) readNotificationOutcomes(start, end *time.Time) ([]models.ExtensionNotificationOutcome, error) {
	if start == nil || end == nil {
		return nil, nil
	}
	var rows []models.ExtensionNotificationOutcome
	if err := o.db.Where("extension_key = ? AND comparison_phase = ? AND compared_at >= ? AND compared_at <= ?", gpfsExtensionKey, preSendPhase, start.UTC().Add(-5*time.Second), end.UTC().Add(5*time.Second)).
		Order("outcome_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (o *observer) allNotificationOutcomes(until time.Time) ([]models.ExtensionNotificationOutcome, error) {
	var rows []models.ExtensionNotificationOutcome
	if err := o.db.Where("extension_key = ? AND comparison_phase = ? AND outcome_at <= ?", gpfsExtensionKey, preSendPhase, until.UTC()).
		Order("outcome_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func fingerprintDiscontinuities(current, history []models.ExtensionNotificationOutcome) int64 {
	if len(current) == 0 {
		return 0
	}
	currentIDs := map[uint]struct{}{}
	for _, row := range current {
		currentIDs[row.ID] = struct{}{}
	}
	latestFailed := map[string]string{}
	for _, row := range history {
		if _, isCurrent := currentIDs[row.ID]; isCurrent {
			continue
		}
		if row.DeliveryStatus != "failed" || row.NextRetryAt == nil {
			continue
		}
		for _, key := range findingKeys(row.FindingKeys) {
			latestFailed[key] = row.IdempotencyKey
		}
	}
	var discontinuities int64
	for _, row := range current {
		for _, key := range findingKeys(row.FindingKeys) {
			if previous, ok := latestFailed[key]; ok && previous != row.IdempotencyKey {
				discontinuities++
			}
		}
	}
	return discontinuities
}

func duplicateSuccessfulFingerprints(current, history []models.ExtensionNotificationOutcome) int64 {
	currentIDs := map[uint]struct{}{}
	currentSuccessful := map[string]int64{}
	historicalSuccessful := map[string]int64{}
	for _, row := range current {
		currentIDs[row.ID] = struct{}{}
		if row.DeliveryStatus == "success" && strings.TrimSpace(row.IdempotencyKey) != "" {
			currentSuccessful[row.IdempotencyKey]++
		}
	}
	for _, row := range history {
		if _, isCurrent := currentIDs[row.ID]; isCurrent {
			continue
		}
		if row.DeliveryStatus == "success" && strings.TrimSpace(row.IdempotencyKey) != "" {
			historicalSuccessful[row.IdempotencyKey]++
		}
	}
	var duplicates int64
	for key, count := range currentSuccessful {
		if count > 1 {
			duplicates += count - 1
		}
		if historicalSuccessful[key] > 0 {
			duplicates += count
		}
	}
	return duplicates
}

func (o *observer) readExtensionStates() ([]models.ExtensionState, error) {
	var rows []models.ExtensionState
	if err := o.db.Where("extension_key = ?", gpfsExtensionKey).Order("id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (o *observer) loadState() error {
	data, err := os.ReadFile(o.outputPath)
	if errors.Is(err, os.ErrNotExist) {
		now := time.Now().UTC()
		o.state = observerState{
			Version:       1,
			ExtensionKey:  gpfsExtensionKey,
			TargetCycles:  targetCycles,
			Status:        "waiting_for_active",
			StartedAt:     now,
			Cycles:        []cycleRecord{},
			LastUpdatedAt: now,
		}
		return o.persistState()
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &o.state); err != nil {
		return err
	}
	if o.state.ExtensionKey != gpfsExtensionKey || o.state.TargetCycles != targetCycles {
		return fmt.Errorf("observer state belongs to another configuration")
	}
	return nil
}

func (o *observer) persistState() error {
	if o.state.Version == 0 {
		o.state.Version = 1
	}
	if o.state.ExtensionKey == "" {
		o.state.ExtensionKey = gpfsExtensionKey
	}
	if o.state.TargetCycles == 0 {
		o.state.TargetCycles = targetCycles
	}
	o.state.LastUpdatedAt = time.Now().UTC()
	if err := os.MkdirAll(filepath.Dir(o.outputPath), 0o750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(o.state, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(o.outputPath), ".gpfs-active-canary-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, o.outputPath)
}

func (o *observer) block(reason string) {
	o.state.Status = "blocked"
	o.state.Blockers = appendUnique(o.state.Blockers, reason)
	now := time.Now().UTC()
	o.state.CompletedAt = &now
	o.logger.Printf("GPFS_ACTIVE_CANARY_BLOCKED reason=%s", reason)
	_ = o.persistState()
}

func summarizeStates(rows []models.ExtensionState, capturedAt time.Time) stateSnapshot {
	result := stateSnapshot{CapturedAt: capturedAt.UTC(), Count: int64(len(rows))}
	for _, row := range rows {
		state := strings.ToLower(jsonString(row.Data["state"]))
		if state == "firing" {
			result.FiringCount++
		}
		if strings.TrimSpace(row.PendingClaimID) != "" {
			result.PendingClaimCount++
		}
		if row.NextRetryAt != nil {
			result.PendingRetryCount++
		}
		if row.LastNotificationAt != nil && (result.LastNotificationAt == nil || row.LastNotificationAt.After(*result.LastNotificationAt)) {
			value := row.LastNotificationAt.UTC()
			result.LastNotificationAt = &value
		}
		if row.NextRetryAt != nil && (result.NextRetryAt == nil || row.NextRetryAt.After(*result.NextRetryAt)) {
			value := row.NextRetryAt.UTC()
			result.NextRetryAt = &value
		}
	}
	return result
}

func stateAnomalies(rows []models.ExtensionState, at time.Time) []string {
	var result []string
	for _, row := range rows {
		if row.LastNotificationAt != nil && row.LastNotificationAt.After(at.Add(2*time.Minute)) {
			result = append(result, fmt.Sprintf("state=%s last_notification_at is in the future", row.StateKey))
		}
		if row.NextRetryAt != nil && row.NextRetryAt.After(at.Add(2*time.Minute)) && strings.TrimSpace(row.LastError) == "" {
			result = append(result, fmt.Sprintf("state=%s next_retry_at has no last_error", row.StateKey))
		}
		if row.PendingClaimID != "" && row.PendingClaimExpiresAt != nil && row.PendingClaimExpiresAt.Before(at) {
			result = append(result, fmt.Sprintf("state=%s pending claim is expired", row.StateKey))
		}
	}
	sort.Strings(result)
	return result
}

func quotaScopeSummary(rows []models.ExtensionState) map[string][]quotaScope {
	result := map[string][]quotaScope{}
	seen := map[string]map[string]struct{}{}
	for _, row := range rows {
		evidence := jsonObject(row.Data["evidence"])
		cluster := strings.TrimSpace(jsonString(evidence["cluster_code"]))
		if cluster == "" {
			continue
		}
		if _, ok := seen[cluster]; !ok {
			seen[cluster] = map[string]struct{}{}
			result[cluster] = []quotaScope{}
		}
		item := quotaScope{ClusterID: row.ClusterID, Filesystem: jsonString(evidence["filesystem"]), QuotaScope: jsonString(evidence["quota_scope"]), Fileset: jsonString(evidence["fileset"])}
		key := fmt.Sprintf("%d|%s|%s|%s", item.ClusterID, item.Filesystem, item.QuotaScope, item.Fileset)
		if _, ok := seen[cluster][key]; ok {
			continue
		}
		seen[cluster][key] = struct{}{}
		result[cluster] = append(result[cluster], item)
	}
	for key := range result {
		sort.Slice(result[key], func(i, j int) bool {
			if result[key][i].Filesystem != result[key][j].Filesystem {
				return result[key][i].Filesystem < result[key][j].Filesystem
			}
			return result[key][i].Fileset < result[key][j].Fileset
		})
	}
	return result
}

func outcomeCounts(rows []models.ExtensionNotificationOutcome) (success, failure, preparation, sender int64) {
	for _, row := range rows {
		if row.DeliveryStatus == "success" {
			success++
		} else if row.DeliveryStatus == "failed" {
			failure++
		}
		if row.PreparationStatus != "success" {
			preparation++
		}
		if row.SenderCalled && row.DeliveryStatus != "success" {
			sender++
		}
	}
	return
}

func findingKeys(raw models.JSONB) []string {
	value, ok := raw["keys"]
	if !ok {
		return nil
	}
	switch typed := value.(type) {
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			result = append(result, jsonString(item))
		}
		return result
	case []string:
		return append([]string(nil), typed...)
	default:
		return nil
	}
}

func mergeIntMap(dst map[string]int64, src models.JSONB) {
	for key, raw := range src {
		dst[key] += jsonInt(raw)
	}
}

func jsonObject(raw any) models.JSONB {
	switch typed := raw.(type) {
	case models.JSONB:
		return typed
	case map[string]any:
		return models.JSONB(typed)
	default:
		return models.JSONB{}
	}
}

func jsonString(raw any) string {
	if raw == nil {
		return ""
	}
	value := strings.TrimSpace(fmt.Sprint(raw))
	if value == "<nil>" {
		return ""
	}
	return value
}

func jsonInt(raw any) int64 {
	switch typed := raw.(type) {
	case int:
		return int64(typed)
	case int8:
		return int64(typed)
	case int16:
		return int64(typed)
	case int32:
		return int64(typed)
	case int64:
		return typed
	case uint:
		return int64(typed)
	case uint64:
		return int64(typed)
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return 0
		}
		return int64(typed)
	case float32:
		return int64(typed)
	default:
		var value int64
		_, _ = fmt.Sscan(strings.TrimSpace(fmt.Sprint(raw)), &value)
		return value
	}
}

func (task taskSnapshot) LastStartedAtOrNow() time.Time {
	if task.LastStartedAt != nil {
		return task.LastStartedAt.UTC()
	}
	return time.Now().UTC()
}

func (task taskSnapshot) LastFinishedAtOrNow() time.Time {
	if task.LastFinishedAt != nil {
		return task.LastFinishedAt.UTC()
	}
	return time.Now().UTC()
}

func openLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640)
}

func appendUnique(values []string, additions ...string) []string {
	seen := make(map[string]struct{}, len(values)+len(additions))
	for _, value := range values {
		seen[value] = struct{}{}
	}
	for _, value := range additions {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	return values
}
