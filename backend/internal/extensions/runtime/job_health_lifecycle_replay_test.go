package runtime

// This file is an opt-in acceptance harness for the Job Health migration. It
// is deliberately a test, rather than a production replay API: it reads real
// archived samples, builds a temporary provider source, and runs the normal
// Provider -> Observation -> Rule Engine -> State Shadow -> Notification
// Shadow path against an in-memory state namespace. It never writes the
// production State/AlertEvent tables and it never supplies a Sender.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const (
	replayJobHealthIdleRule       = "job-health-idle-window-ratio"
	replayJobHealthOverloadedRule = "job-health-overloaded-sustained"
)

type replayJobHealthPhase struct {
	job         models.JobCurrent
	rows        []models.JobHistorySample
	ruleKey     string
	legacyMatch bool
}

type replayJobHealthSource struct {
	phases []replayJobHealthPhase
}

func (source *replayJobHealthSource) ObserveJobs(_ context.Context, query extensions.JobHealthObservationQuery) (extensions.JobHealthObservationResult, error) {
	records := make([]extensions.JobHealthObservationRecord, 0, len(source.phases))
	for _, phase := range source.phases {
		if phase.job.LastSeenAt.IsZero() {
			phase.job.LastSeenAt = query.SnapshotCutoff.UTC()
		}
		if phase.job.LastObservedAt.IsZero() {
			phase.job.LastObservedAt = query.SnapshotCutoff.UTC()
		}
		identity := jobmonitoring.CanonicalJobIdentity(phase.job.JobID, mergeJobIdentityValues(phase.job.Labels, phase.job.Values))
		records = append(records, buildJobHealthObservationRecord(phase.job, identity, phase.rows, query.SnapshotCutoff.UTC(), query.IdleWindow, query.IdleMinSamples, query.IdleCoverageRatio, query.OverloadedDuration))
	}
	return extensions.JobHealthObservationResult{
		Records: records,
		Stats:   models.JSONB{"candidate_objects": len(records), "evaluable_objects": len(records), "replay": true},
		Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK, Code: "replay_fixture_from_archived_samples"}},
	}, nil
}

func (source *replayJobHealthSource) Query(_ context.Context, query extensions.JobHealthQuery) (extensions.JobHealthQueryResult, error) {
	records := make([]extensions.JobHealthAlertRecord, 0, len(source.phases))
	for index, phase := range source.phases {
		if !phase.legacyMatch {
			continue
		}
		identity := jobmonitoring.CanonicalJobIdentity(phase.job.JobID, mergeJobIdentityValues(phase.job.Labels, phase.job.Values))
		displayID := identity.DisplayJobID
		if displayID == "" {
			displayID = phase.job.JobID
		}
		event := models.AlertEvent{
			ID: uint(index + 1), ClusterID: phase.job.ClusterID, Status: "firing", Severity: "warning",
			Fingerprint: fmt.Sprintf("replay:%d:%s:%s", phase.job.ClusterID, displayID, phase.ruleKey),
			Labels: models.JSONB{
				"job_id": displayID, "display_job_id": displayID,
				"internal_job_id": identity.InternalJobID, "user": phase.job.User,
			},
			FirstFiredAt: query.SnapshotCutoff.UTC(), LastFiredAt: query.SnapshotCutoff.UTC(), UpdatedAt: query.SnapshotCutoff.UTC(),
		}
		rule := models.AlertRule{
			ID: uint(index + 1), Key: phase.ruleKey, DefinitionKey: phase.ruleKey, Name: phase.ruleKey,
			Severity: "warning", Description: phase.ruleKey,
		}
		records = append(records, extensions.JobHealthAlertRecord{
			Rule: rule, Event: event, Job: phase.job, JobID: displayID,
			ObservedAt: query.SnapshotCutoff.UTC(), Quality: extensions.DataQuality{Status: extensions.DataQualityOK},
		})
	}
	if len(records) == 0 {
		return extensions.JobHealthQueryResult{
			Stats:   models.JSONB{"candidate_objects": len(source.phases), "matched_objects": 0, "replay": true},
			Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK, Code: "replay_fixture_from_archived_samples"}},
		}, nil
	}
	return extensions.JobHealthQueryResult{
		Records: records,
		Stats:   models.JSONB{"candidate_objects": len(source.phases), "matched_objects": len(records), "replay": true},
		Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK, Code: "replay_fixture_from_archived_samples"}},
	}, nil
}

type replayStateStore struct {
	records map[string]extensions.StateRecord
}

func newReplayStateStore() *replayStateStore {
	return &replayStateStore{records: map[string]extensions.StateRecord{}}
}

func replayStateKey(key extensions.StateKey) string {
	return fmt.Sprintf("%s:%s:%d:%s:%s", key.ExtensionKey, key.RuleKey, key.ClusterID, key.ObjectType, key.ObjectKey)
}

func (store *replayStateStore) Get(_ context.Context, key extensions.StateKey) (extensions.StateRecord, bool, error) {
	record, ok := store.records[replayStateKey(key)]
	return record, ok, nil
}

func (store *replayStateStore) List(_ context.Context, query extensions.StateQuery) ([]extensions.StateRecord, error) {
	result := make([]extensions.StateRecord, 0)
	for _, record := range store.records {
		if record.Key.ExtensionKey == query.ExtensionKey && record.Key.RuleKey == query.RuleKey && record.Key.ObjectType == query.ObjectType {
			result = append(result, record)
		}
	}
	return result, nil
}

func (store *replayStateStore) Observe(_ context.Context, key extensions.StateKey, observation extensions.StateObservation) error {
	record := store.records[replayStateKey(key)]
	record.Key = key
	record.SchemaVersion = 1
	record.Data = observation.Data
	record.LastObservedAt = observation.ObservedAt
	store.records[replayStateKey(key)] = record
	return nil
}

func (store *replayStateStore) ClaimNotification(context.Context, extensions.StateKey, extensions.NotificationClaimRequest) (extensions.NotificationClaim, bool, error) {
	return extensions.NotificationClaim{}, false, nil
}

func (store *replayStateStore) MarkNotificationSucceeded(context.Context, extensions.StateKey, string, uint, time.Time) error {
	return nil
}

func (store *replayStateStore) MarkNotificationFailed(context.Context, extensions.StateKey, string, time.Time, string) error {
	return nil
}

func replayConfig(ruleKey string) models.JSONB {
	return models.JSONB{
		"source": models.JSONB{"cluster_codes": []any{"hanhai22", "hanhai25"}},
		"query": models.JSONB{
			"rule_keys": []any{ruleKey}, "idle_window_seconds": float64(6 * 60 * 60),
			"idle_min_samples": float64(60), "idle_min_coverage_ratio": 0.8,
			"idle_ratio_threshold": 0.6, "idle_min_elapsed_seconds": float64(6 * 60 * 60),
			"overloaded_duration_seconds": float64(30 * 60),
		},
		"policy":       models.JSONB{"max_data_age_seconds": float64(5 * 60), "cooldown_seconds": float64(7 * 24 * 60 * 60)},
		"notification": models.JSONB{"channel_key": "job-health-replay-dry-run", "subject": "Job Health replay", "content_type": "text/plain; charset=UTF-8"},
	}
}

type replayObjectStep struct {
	Object            string
	DisplayJobID      string
	InternalJobID     string
	EvaluatedAt       time.Time
	RuleMatched       bool
	LegacyState       string
	ShadowState       string
	ProjectedState    string
	LegacyShouldSend  bool
	ShadowShouldSend  bool
	ProjectedSend     bool
	LegacyCooldown    *time.Time
	ShadowCooldown    *time.Time
	ProjectedCooldown *time.Time
	DedupKey          string
	WouldSend         bool
	Suppression       string
	Mismatch          []string
}

type replayStep struct {
	Name             string
	RuleKey          string
	EvaluatedAt      time.Time
	Objects          []replayObjectStep
	Notification     []extensions.NotificationPlanComparison
	Unexplained      []string
	SenderCalled     int
	ExternalDelivery int
}

func TestJobHealthLifecycleReplayFromArchivedSamples(t *testing.T) {
	db := openExtensionIntegrationDB(t)
	fixtures := loadJobHealthReplayFixtures(t, db)
	providerRegistry := builtin.NewProviderRegistry()
	notificationFormatter := NewPostgresJobHealthNotificationFormatter(db)

	ordinary := runOrdinaryIdleReplay(t, providerRegistry, notificationFormatter, fixtures)
	array := runArrayCooldownReplay(t, providerRegistry, notificationFormatter, fixtures)
	overloaded := runOverloadedReplay(t, providerRegistry, notificationFormatter, fixtures)

	logReplayTimeline(t, "ordinary idle/rearm", ordinary)
	logReplayTimeline(t, "array cooldown isolation", array)
	logReplayTimeline(t, "overloaded duration/recovery", overloaded)

	for _, scenario := range [][]replayStep{ordinary, array, overloaded} {
		for _, step := range scenario {
			if len(step.Unexplained) > 0 {
				t.Fatalf("unexplained lifecycle mismatch in %s: %v", step.Name, step.Unexplained)
			}
			if step.SenderCalled != 0 || step.ExternalDelivery != 0 {
				t.Fatalf("replay must not call a sender: %#v", step)
			}
		}
	}

	assertOrdinaryLifecycle(t, ordinary)
	assertArrayLifecycle(t, array)
	assertOverloadedLifecycle(t, overloaded)
	t.Logf("Job Health lifecycle replay completed from real archived samples; shadow namespace=%s; sender_called=0 external_delivery=0 pending_retry=0", extensions.StateShadowExtensionKey(builtin.JobHealthExtensionKey))
}

type jobHealthReplayFixtures struct {
	idleJob       models.JobCurrent
	normalJob     models.JobCurrent
	arrayJobs     []models.JobCurrent
	overloadedJob models.JobCurrent
	idleRows      []models.JobHistorySample
	normalRows    []models.JobHistorySample
	overloadedRow models.JobHistorySample
}

func loadJobHealthReplayFixtures(t *testing.T, db *gorm.DB) jobHealthReplayFixtures {
	t.Helper()
	var rows []models.JobHistorySample
	err := db.WithContext(context.Background()).Where("cluster_id IN ? AND job_id IN ?", []uint{1, 2}, []string{"1185147", "244563_1", "244563_2", "244563_3", "246969_1"}).
		Where("values->>'data_quality' = ? AND values->>'data_quality.cpu' IN ? AND values->>'data_quality.memory' IN ? AND values->>'data_quality.processes' IN ?", "ok", []string{"observed", "observed_zero"}, []string{"observed", "observed_zero"}, []string{"observed", "observed_zero"}).
		Order("cluster_id ASC, job_id ASC, observed_at ASC, id ASC").Find(&rows).Error
	if err != nil {
		t.Fatalf("load real Job Health samples: %v", err)
	}
	byID := map[string][]models.JobHistorySample{}
	for _, row := range rows {
		byID[fmt.Sprintf("%d:%s", row.ClusterID, row.JobID)] = append(byID[fmt.Sprintf("%d:%s", row.ClusterID, row.JobID)], row)
	}
	get := func(clusterID uint, jobID string) []models.JobHistorySample {
		result := append([]models.JobHistorySample(nil), byID[fmt.Sprintf("%d:%s", clusterID, jobID)]...)
		if len(result) == 0 {
			t.Fatalf("no valid archived samples for cluster=%d job=%s", clusterID, jobID)
		}
		return result
	}
	idleRows := get(1, "1185147")
	normalRows := get(2, "244563_1")
	oomRows := get(2, "246969_1")
	var overloadedRow models.JobHistorySample
	for _, row := range oomRows {
		if strings.EqualFold(row.Health, "overloaded") {
			overloadedRow = row
			break
		}
	}
	if overloadedRow.ID == 0 {
		t.Fatal("no valid archived overloaded sample for the duration replay")
	}
	makeJob := func(row models.JobHistorySample, displayID string, clusterCode string) models.JobCurrent {
		elapsed := 8 * 60 * 60.0
		return models.JobCurrent{
			ClusterID: row.ClusterID, Cluster: models.Cluster{ID: row.ClusterID, Code: clusterCode}, JobID: displayID,
			User: row.User, JobName: row.JobName, State: "RUNNING", Health: "normal", Partition: row.Partition,
			CPU: row.CPU, Memory: row.Memory, Processes: row.Processes, ElapsedSeconds: &elapsed,
			Labels: row.Labels, Values: row.Values, Active: true, Terminal: false,
			FirstObservedAt: row.ObservedAt.Add(-8 * time.Hour), LastObservedAt: row.ObservedAt, LastSeenAt: row.ObservedAt,
		}
	}
	idleJob := makeJob(idleRows[len(idleRows)-1], "1185147", "hanhai22")
	normalJob := makeJob(normalRows[len(normalRows)-1], "244563_1", "hanhai25")
	arrayJobs := make([]models.JobCurrent, 0, 3)
	for index, id := range []string{"244563_1", "244563_2", "244563_3"} {
		job := normalJob
		job.JobID = id
		job.Values = cloneReplayJSON(normalRows[len(normalRows)-1].Values)
		job.Labels = cloneReplayJSON(normalRows[len(normalRows)-1].Labels)
		arrayJobs = append(arrayJobs, job)
		_ = index
	}
	overloadedJob := makeJob(overloadedRow, "246969_1", "hanhai25")
	overloadedJob.Health = "overloaded"
	return jobHealthReplayFixtures{
		idleJob: idleJob, normalJob: normalJob, arrayJobs: arrayJobs, overloadedJob: overloadedJob,
		idleRows: idleRows, normalRows: normalRows, overloadedRow: overloadedRow,
	}
}

func cloneReplayJSON(value models.JSONB) models.JSONB {
	result := models.JSONB{}
	for key, item := range value {
		result[key] = item
	}
	return result
}

func normalizeReplayRows(rows []models.JobHistorySample, start time.Time) []models.JobHistorySample {
	if len(rows) == 0 {
		return nil
	}
	result := make([]models.JobHistorySample, len(rows))
	for index, row := range rows {
		result[index] = row
		result[index].ObservedAt = start.Add(time.Duration(index) * (6 * time.Hour) / time.Duration(len(rows)-1))
	}
	return result
}

func repeatedReplayRows(row models.JobHistorySample, times []time.Time) []models.JobHistorySample {
	result := make([]models.JobHistorySample, 0, len(times))
	for index, at := range times {
		copyRow := row
		copyRow.ID = row.ID + uint(index)
		copyRow.ObservedAt = at
		result = append(result, copyRow)
	}
	return result
}

func continuousReplayRows(row models.JobHistorySample, end time.Time, duration time.Duration) []models.JobHistorySample {
	if duration <= 0 {
		return repeatedReplayRows(row, []time.Time{end})
	}
	start := end.Add(-duration)
	times := make([]time.Time, 0, int(duration/(5*time.Minute))+2)
	for at := start; at.Before(end); at = at.Add(5 * time.Minute) {
		times = append(times, at)
	}
	times = append(times, end)
	return repeatedReplayRows(row, times)
}

func runOrdinaryIdleReplay(t *testing.T, registry *extensions.ProviderRegistry, formatter extensions.JobHealthNotificationFormatter, fixtures jobHealthReplayFixtures) []replayStep {
	base := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	steps := []struct {
		name string
		at   time.Time
		idle bool
	}{
		{"T0 normal", base, false}, {"T1 idle", base.Add(time.Hour), true}, {"T2 idle/cooldown", base.Add(2 * time.Hour), true},
		{"T3 normal/rearm", base.Add(3 * time.Hour), false}, {"T4 idle/refire", base.Add(8 * 24 * time.Hour), true},
	}
	store := newReplayStateStore()
	result := make([]replayStep, 0, len(steps))
	var lastFinding *extensions.Finding
	for _, item := range steps {
		rows := normalizeReplayRows(fixtures.normalRows, item.at.Add(-6*time.Hour))
		if item.idle {
			rows = normalizeReplayRows(fixtures.idleRows, item.at.Add(-6*time.Hour))
		}
		step, finding := runReplayStep(t, registry, formatter, store, replayJobHealthPhase{job: replayJobAt(fixtures.idleJob, item.at), rows: rows, ruleKey: replayJobHealthIdleRule, legacyMatch: item.idle}, item.name, item.at, lastFinding)
		lastFinding = finding
		result = append(result, step)
	}
	return result
}

func runArrayCooldownReplay(t *testing.T, registry *extensions.ProviderRegistry, formatter extensions.JobHealthNotificationFormatter, fixtures jobHealthReplayFixtures) []replayStep {
	base := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	store := newReplayStateStore()
	result := make([]replayStep, 0, 3)
	phases := []struct {
		name string
		at   time.Time
		idle map[string]bool
	}{
		{"T0 all normal", base, map[string]bool{"244563_1": false, "244563_2": false, "244563_3": false}},
		{"T1 task-1 idle", base.Add(time.Hour), map[string]bool{"244563_1": true, "244563_2": false, "244563_3": false}},
		{"T2 task-1 cooldown/task-2 first fire", base.Add(2 * time.Hour), map[string]bool{"244563_1": true, "244563_2": true, "244563_3": false}},
		{"T3 all normal/rearm", base.Add(3 * time.Hour), map[string]bool{"244563_1": false, "244563_2": false, "244563_3": false}},
	}
	for _, phase := range phases {
		batch := make([]replayJobHealthPhase, 0, len(fixtures.arrayJobs))
		for _, job := range fixtures.arrayJobs {
			job = replayJobAt(job, phase.at)
			rows := normalizeReplayRows(fixtures.normalRows, phase.at.Add(-6*time.Hour))
			if phase.idle[job.JobID] {
				rows = normalizeReplayRows(fixtures.idleRows, phase.at.Add(-6*time.Hour))
			}
			batch = append(batch, replayJobHealthPhase{job: job, rows: rows, ruleKey: replayJobHealthIdleRule, legacyMatch: phase.idle[job.JobID]})
		}
		step, _ := runReplayStepWithPhases(t, registry, formatter, store, batch, phase.name, phase.at, nil)
		result = append(result, step)
	}
	return result
}

func runOverloadedReplay(t *testing.T, registry *extensions.ProviderRegistry, formatter extensions.JobHealthNotificationFormatter, fixtures jobHealthReplayFixtures) []replayStep {
	base := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	store := newReplayStateStore()
	result := make([]replayStep, 0, 9)
	steps := []struct {
		name     string
		at       time.Time
		duration time.Duration
		normal   bool
	}{
		{"T0 normal", base, 0, true},
		{"T1 overloaded 1795s", base.Add(30*time.Minute - 5*time.Second), 1795 * time.Second, false},
		{"T2 overloaded 1800s", base.Add(30 * time.Minute), 1800 * time.Second, false},
		{"T3 overloaded 1805s", base.Add(30*time.Minute + 5*time.Second), 1805 * time.Second, false},
		{"T4 normal/recovery", base.Add(31 * time.Minute), 0, true},
		{"T5 overloaded gap reset", base.Add(41 * time.Minute), 0, false},
		{"T6 overloaded after reset 300s", base.Add(46 * time.Minute), 300 * time.Second, false},
		{"T7 overloaded refire after cooldown", base.Add(8 * 24 * time.Hour), 1800 * time.Second, false},
	}
	for _, item := range steps {
		job := replayJobAt(fixtures.overloadedJob, item.at)
		if item.normal {
			job.Health = "normal"
			rows := []models.JobHistorySample{fixtures.overloadedRow}
			rows[0].Health = "normal"
			rows[0].ObservedAt = item.at.Add(-time.Minute)
			step, _ := runReplayStep(t, registry, formatter, store, replayJobHealthPhase{job: job, rows: rows, ruleKey: replayJobHealthOverloadedRule, legacyMatch: false}, item.name, item.at, nil)
			result = append(result, step)
			continue
		}
		job.Health = "overloaded"
		var rows []models.JobHistorySample
		if item.name == "T5 overloaded gap reset" {
			rows = repeatedReplayRows(fixtures.overloadedRow, []time.Time{item.at.Add(-10 * time.Minute), item.at})
		} else if item.name == "T6 overloaded after reset 300s" {
			rows = repeatedReplayRows(fixtures.overloadedRow, []time.Time{item.at.Add(-5 * time.Minute), item.at})
		} else {
			rows = continuousReplayRows(fixtures.overloadedRow, item.at, item.duration)
		}
		step, _ := runReplayStep(t, registry, formatter, store, replayJobHealthPhase{job: job, rows: rows, ruleKey: replayJobHealthOverloadedRule, legacyMatch: item.duration >= 1800*time.Second}, item.name, item.at, nil)
		result = append(result, step)
	}
	return result
}

func replayJobAt(job models.JobCurrent, at time.Time) models.JobCurrent {
	job.LastSeenAt = at
	job.LastObservedAt = at
	job.UpdatedAt = at
	return job
}

func runReplayStep(t *testing.T, registry *extensions.ProviderRegistry, formatter extensions.JobHealthNotificationFormatter, store *replayStateStore, phase replayJobHealthPhase, name string, at time.Time, previousFinding *extensions.Finding) (replayStep, *extensions.Finding) {
	return runReplayStepWithPhases(t, registry, formatter, store, []replayJobHealthPhase{phase}, name, at, previousFinding)
}

func runReplayStepWithPhases(t *testing.T, registry *extensions.ProviderRegistry, formatter extensions.JobHealthNotificationFormatter, store *replayStateStore, phases []replayJobHealthPhase, name string, at time.Time, previousFinding *extensions.Finding) (replayStep, *extensions.Finding) {
	t.Helper()
	if len(phases) == 0 {
		t.Fatalf("%s replay phase is empty", name)
	}
	phase := phases[0]
	source := &replayJobHealthSource{phases: phases}
	config := replayConfig(phase.ruleKey)
	request := extensions.EvaluationRequest{ExtensionKey: builtin.JobHealthExtensionKey, Config: config, Now: at, Snapshot: extensions.NewEvaluationSnapshot(builtin.JobHealthExtensionKey, at), Runtime: extensions.Runtime{
		JobHealth: source, JobHealthObservations: source, JobHealthNotifications: formatter, State: store,
	}}
	provider, ok := registry.Get(builtin.JobHealthExtensionKey)
	if !ok {
		t.Fatal("job-health provider is not registered")
	}
	legacy, err := provider.Evaluate(context.Background(), request)
	if err != nil {
		t.Fatalf("%s legacy evaluate: %v", name, err)
	}
	shadowProvider := provider.(extensions.ShadowProvider)
	observationResult, err := shadowProvider.Observe(context.Background(), extensions.ObservationRequest{ExtensionKey: request.ExtensionKey, Config: config, Now: at, Snapshot: request.Snapshot, Runtime: request.Runtime})
	if err != nil {
		t.Fatalf("%s observe: %v", name, err)
	}
	rules, err := provider.(extensions.RuleDefinitionsProvider).BuildRuleDefinitions(config)
	if err != nil || len(rules) != 1 {
		t.Fatalf("%s rule definitions: rules=%#v err=%v", name, rules, err)
	}
	ruleResult, err := extensions.NewRuleEngine().Evaluate(context.Background(), extensions.RuleEvaluationRequest{Rule: rules[0], Observations: observationResult.Observations, Now: at})
	if err != nil {
		t.Fatalf("%s rule evaluate: %v", name, err)
	}
	condition := buildReplayCondition(legacy, observationResult, ruleResult, rules[0], phase.ruleKey, previousFinding, at)
	stateResult, err := extensions.NewStateShadowEngine().Evaluate(context.Background(), request, condition)
	if err != nil {
		t.Fatalf("%s state shadow: %v", name, err)
	}
	if err := extensions.PersistStateShadowResult(context.Background(), store, stateResult); err != nil {
		t.Fatalf("%s persist projected state: %v", name, err)
	}
	notificationResult, err := extensions.NewNotificationShadowEngine(registry).Evaluate(context.Background(), request, condition, stateResult)
	if err != nil {
		t.Fatalf("%s notification shadow: %v", name, err)
	}
	if err := extensions.PersistNotificationShadowResult(context.Background(), store, notificationResult); err != nil {
		t.Fatalf("%s persist notification shadow: %v", name, err)
	}
	updateReplayLegacyState(store, condition, stateResult, at)
	step := replayStep{Name: name, RuleKey: phase.ruleKey, EvaluatedAt: at.UTC(), Notification: notificationResult.Groups}
	var nextFinding *extensions.Finding
	for _, object := range stateResult.Objects {
		for _, conditionObject := range condition.Objects {
			if conditionObject.ObjectIdentity.Key == object.ObjectIdentity.Key && conditionObject.LegacyFinding != nil && conditionObject.LegacyResult {
				copyFinding := *conditionObject.LegacyFinding
				nextFinding = &copyFinding
				break
			}
		}
		mismatch := append([]string(nil), object.MismatchCategories...)
		step.Objects = append(step.Objects, replayObjectStep{Object: object.ObjectIdentity.Key, DisplayJobID: fmt.Sprint(object.ObjectIdentity.Fields["job_id"]), InternalJobID: fmt.Sprint(object.ObjectIdentity.Fields["internal_job_id"]), EvaluatedAt: at.UTC(), RuleMatched: object.ShadowNextState == "firing" || object.ShadowNextState == "active" || object.ShadowNextState == "cooldown", LegacyState: object.LegacyNextState, ShadowState: object.ShadowNextState, ProjectedState: object.ProjectedPostSendState.NextState, LegacyShouldSend: object.LegacyShouldNotify, ShadowShouldSend: object.ShadowShouldNotify, ProjectedSend: object.ProjectedPostSendState.ShouldNotify, LegacyCooldown: object.LegacyCooldownUntil, ShadowCooldown: object.ShadowCooldownUntil, ProjectedCooldown: object.ProjectedPostSendState.CooldownUntil, DedupKey: object.ShadowDedupKey, WouldSend: object.ShadowShouldNotify, Suppression: object.TransitionReason, Mismatch: mismatch})
		if object.Mismatch {
			step.Unexplained = append(step.Unexplained, fmt.Sprintf("%s:%s:%v", object.ObjectIdentity.Key, object.RuleKey, mismatch))
		}
	}
	for _, group := range notificationResult.Groups {
		if group.Mismatch {
			step.Unexplained = append(step.Unexplained, fmt.Sprintf("notification:%s:%v", group.GroupKey, group.MismatchCategories))
		}
	}
	sort.Strings(step.Unexplained)
	if nextFinding == nil && previousFinding != nil {
		copyFinding := *previousFinding
		nextFinding = &copyFinding
	}
	return step, nextFinding
}

func buildReplayCondition(legacy extensions.EvaluationResult, observations extensions.ObservationResult, ruleResult extensions.RuleEvaluationResult, rule extensions.RuleDefinition, ruleKey string, previousFinding *extensions.Finding, at time.Time) extensions.ShadowEvaluationResult {
	legacyByObject := map[string]extensions.Finding{}
	for _, finding := range legacy.Findings {
		identity, err := replayJobHealthIdentityFromFinding(finding)
		if err == nil {
			legacyByObject[identity.Key] = finding
		}
	}
	observationsByObject := map[string][]extensions.Observation{}
	for _, observation := range observations.Observations {
		observationsByObject[observation.ObjectIdentity.Key] = append(observationsByObject[observation.ObjectIdentity.Key], observation)
	}
	ruleByObject := map[string]extensions.RuleMatch{}
	for _, match := range ruleResult.Matches {
		ruleByObject[match.ObjectIdentity.Key] = match
	}
	keys := map[string]struct{}{}
	for key := range legacyByObject {
		keys[key] = struct{}{}
	}
	for key := range observationsByObject {
		keys[key] = struct{}{}
	}
	result := extensions.ShadowEvaluationResult{ExtensionKey: builtin.JobHealthExtensionKey, RuleKey: ruleKey, ComparisonPhase: extensions.ShadowComparisonPhasePreSend, ComparedAt: at.UTC(), EvaluationID: extensions.NewEvaluationSnapshot(builtin.JobHealthExtensionKey, at).ID, EvaluatedAt: at.UTC(), SnapshotCutoff: at.UTC(), Rule: rule, Rules: []extensions.RuleDefinition{rule}, LegacyQuality: legacy.Quality, ObservationQuality: observations.Quality, Stats: models.JSONB{"objects": 0, "mismatches": 0}}
	objectKeys := make([]string, 0, len(keys))
	for key := range keys {
		objectKeys = append(objectKeys, key)
	}
	sort.Strings(objectKeys)
	for _, key := range objectKeys {
		finding, legacyExists := legacyByObject[key]
		objectObservations := observationsByObject[key]
		identity := extensions.ObjectIdentity{}
		if match, exists := ruleByObject[key]; exists {
			identity = match.ObjectIdentity
		}
		if identity.Key == "" && len(objectObservations) > 0 {
			identity = objectObservations[0].ObjectIdentity
		}
		if identity.Key == "" && legacyExists {
			identity = extensions.ObjectIdentity{Key: extensions.StableObjectKey(fmt.Sprintf("%d:%s", finding.Identity.ClusterID, finding.Identity.ObjectKey)), Fields: models.JSONB{"cluster_id": finding.Identity.ClusterID, "job_id": finding.Identity.ObjectKey, "display_job_id": finding.Identity.ObjectKey, "user": finding.Identity.SubjectKey, "object_type": "slurm_job"}}
		}
		if !legacyExists {
			finding = replayResolvedFinding(identity, objectObservations, previousFinding, at, ruleKey)
		}
		legacyResult := legacyExists
		shadowResult := false
		if _, exists := ruleByObject[key]; exists {
			shadowResult = true
		}
		legacyState := "rearmed"
		if legacyResult {
			legacyState = "firing"
		}
		if !legacyExists && previousFinding != nil && previousFinding.Identity.ObjectKey == identity.Key {
			legacyState = "rearmed"
		}
		legacyObjectKey := identity.Key
		if finding.Identity.ObjectKey != "" {
			legacyObjectKey = finding.Identity.ObjectKey
		}
		comparison := extensions.ShadowObjectComparison{RuleKey: ruleKey, ObjectType: "slurm_job", ObjectIdentity: identity, LegacyObjectIdentity: identity, LegacyResult: legacyResult, RuleResult: shadowResult, LegacyState: legacyState, LegacyFinding: &finding, LegacyStateKey: extensions.StateKey{ExtensionKey: builtin.JobHealthExtensionKey, RuleKey: ruleKey, ClusterID: identity.Fields["cluster_id"].(uint), ObjectType: "slurm_job", ObjectKey: legacyObjectKey}, ComparedAt: at.UTC(), RuleObservations: objectObservations, LegacyEvidence: finding.Evidence, DataQuality: observationQualitiesForReplay(objectObservations)}
		if legacyExists {
			comparison.LegacyStateKey.ObjectKey = finding.Identity.ObjectKey
		}
		result.Objects = append(result.Objects, comparison)
	}
	return result
}

func replayJobHealthIdentityFromFinding(finding extensions.Finding) (extensions.ObjectIdentity, error) {
	evidence := finding.Evidence
	displayJobID := strings.TrimSpace(finding.DisplayID)
	if displayJobID == "" {
		displayJobID = strings.TrimSpace(fmt.Sprint(evidence["job_id"]))
	}
	return extensions.NewObjectIdentity(extensions.ObjectDescriptor{
		Key: "slurm_job", DisplayName: "Slurm 作业", IdentityFields: []string{"cluster_id", "job_id"},
	}, models.JSONB{
		"cluster_id": finding.Identity.ClusterID, "cluster_code": evidence["cluster_code"],
		"job_id": displayJobID, "display_job_id": displayJobID,
		"internal_job_id": evidence["internal_job_id"], "user": evidence["user"],
		"job_name": evidence["job_name"], "partition": evidence["partition"], "state": "RUNNING",
	})
}

func replayResolvedFinding(identity extensions.ObjectIdentity, observations []extensions.Observation, previous *extensions.Finding, at time.Time, ruleKey string) extensions.Finding {
	if previous != nil {
		copyFinding := *previous
		copyFinding.State = "rearmed"
		copyFinding.Notify = boolPointer(false)
		copyFinding.ObservedAt = at.UTC()
		return copyFinding
	}
	clusterID, _ := identity.Fields["cluster_id"].(uint)
	jobID := strings.TrimSpace(fmt.Sprint(identity.Fields["job_id"]))
	user := strings.TrimSpace(fmt.Sprint(identity.Fields["user"]))
	return extensions.Finding{ExtensionKey: builtin.JobHealthExtensionKey, RuleKey: ruleKey, Identity: extensions.FindingIdentity{ClusterID: clusterID, ObjectType: "slurm_job", ObjectKey: jobID, SubjectType: "user", SubjectKey: user}, DisplayID: jobID, State: "rearmed", Notify: boolPointer(false), DedupKey: "replay:" + identity.Key, ObservedAt: at.UTC(), Evidence: models.JSONB{"job_id": jobID, "user": user, "cluster_code": identity.Fields["cluster_code"], "job_context": replayJobFromObservation(identity, observations)}}
}

func replayJobFromObservation(identity extensions.ObjectIdentity, observations []extensions.Observation) models.JobCurrent {
	job := models.JobCurrent{ClusterID: identity.Fields["cluster_id"].(uint), JobID: fmt.Sprint(identity.Fields["job_id"]), User: fmt.Sprint(identity.Fields["user"]), State: "RUNNING", Active: true}
	if value := identity.Fields["cluster_code"]; value != nil {
		job.Cluster.Code = fmt.Sprint(value)
	}
	for _, observation := range observations {
		switch observation.MetricKey {
		case "job_cpu_usage_cores":
			job.CPU, _ = replayFloat(observation.Value)
		case "job_memory_usage_bytes":
			job.Memory, _ = replayFloat(observation.Value)
		case "job_process_count":
			job.Processes, _ = replayFloat(observation.Value)
		}
	}
	return job
}

func replayFloat(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	default:
		return 0, false
	}
}

func boolPointer(value bool) *bool { return &value }

func observationQualitiesForReplay(observations []extensions.Observation) []extensions.DataQuality {
	result := make([]extensions.DataQuality, 0, len(observations))
	for _, observation := range observations {
		result = append(result, observation.DataQuality)
	}
	return result
}

func updateReplayLegacyState(store *replayStateStore, condition extensions.ShadowEvaluationResult, state extensions.StateShadowEvaluationResult, at time.Time) {
	for _, object := range state.Objects {
		clusterID, _ := object.ObjectIdentity.Fields["cluster_id"].(uint)
		objectKey := object.ObjectIdentity.Key
		if object.LegacyStateKey.ObjectKey != "" {
			objectKey = object.LegacyStateKey.ObjectKey
		}
		key := extensions.StateKey{ExtensionKey: builtin.JobHealthExtensionKey, RuleKey: object.RuleKey, ClusterID: clusterID, ObjectType: object.ObjectType, ObjectKey: objectKey}
		record, found, _ := store.Get(context.Background(), key)
		record.Key = key
		if record.Data == nil {
			record.Data = models.JSONB{}
		}
		record.Data["state"] = object.LegacyNextState
		record.Data["armed"] = object.LegacyNextState == "rearmed"
		if object.LegacyShouldNotify {
			now := at.UTC()
			record.LastNotificationAt = &now
		}
		if !found {
			record.SchemaVersion = 1
		}
		observed := at.UTC()
		record.LastObservedAt = &observed
		store.records[replayStateKey(key)] = record
	}
	_ = condition
}

func logReplayTimeline(t *testing.T, label string, steps []replayStep) {
	t.Helper()
	t.Logf("=== %s ===", label)
	for _, step := range steps {
		for _, object := range step.Objects {
			t.Logf("%s at=%s object=%s display=%s rule_match=%t legacy=%s shadow_pre=%s shadow_projected=%s legacy_send=%t shadow_send=%t projected_send=%t cooldown_legacy=%s cooldown_shadow=%s cooldown_projected=%s suppression=%s mismatch=%v", step.Name, object.EvaluatedAt.Format(time.RFC3339), object.Object, object.DisplayJobID, object.RuleMatched, object.LegacyState, object.ShadowState, object.ProjectedState, object.LegacyShouldSend, object.ShadowShouldSend, object.ProjectedSend, formatReplayTime(object.LegacyCooldown), formatReplayTime(object.ShadowCooldown), formatReplayTime(object.ProjectedCooldown), object.Suppression, object.Mismatch)
		}
		if len(step.Notification) > 0 {
			t.Logf("%s notification=%#v", step.Name, step.Notification)
		}
	}
}

func formatReplayTime(value *time.Time) string {
	if value == nil {
		return "-"
	}
	return value.UTC().Format(time.RFC3339)
}

func assertOrdinaryLifecycle(t *testing.T, steps []replayStep) {
	t.Helper()
	if len(steps) != 5 {
		t.Fatalf("ordinary lifecycle steps=%d", len(steps))
	}
	if steps[0].Objects[0].RuleMatched || steps[0].Objects[0].ProjectedState != "rearmed" {
		t.Fatal("ordinary T0 unexpectedly matched")
	}
	if !steps[1].Objects[0].LegacyShouldSend || !steps[1].Objects[0].ShadowShouldSend || !steps[1].Objects[0].ProjectedSend || steps[1].Objects[0].ProjectedCooldown == nil {
		t.Fatal("ordinary T1 did not notify")
	}
	if steps[2].Objects[0].LegacyShouldSend || steps[2].Objects[0].ShadowShouldSend || steps[2].Objects[0].ProjectedSend || steps[2].Objects[0].ProjectedState != "active" {
		t.Fatal("ordinary T2 was not suppressed")
	}
	if steps[3].Objects[0].LegacyState != "rearmed" || steps[3].Objects[0].ShadowState != "rearmed" {
		t.Fatalf("ordinary T3 not rearmed: %#v", steps[3].Objects[0])
	}
	if !steps[4].Objects[0].LegacyShouldSend || !steps[4].Objects[0].ShadowShouldSend || !steps[4].Objects[0].ProjectedSend {
		t.Fatal("ordinary T4 did not refire")
	}
}

func assertArrayLifecycle(t *testing.T, steps []replayStep) {
	t.Helper()
	if len(steps) != 4 {
		t.Fatalf("array lifecycle steps=%d", len(steps))
	}
	var task1, task2 *replayObjectStep
	var task3 *replayObjectStep
	two := steps[2]
	if !strings.Contains(two.Name, "T2") || len(two.Objects) != 3 {
		t.Fatalf("array T2 must evaluate all three tasks in one snapshot: %#v", two)
	}
	for objectIndex := range two.Objects {
		object := &two.Objects[objectIndex]
		switch object.DisplayJobID {
		case "244563_1":
			task1 = object
		case "244563_2":
			task2 = object
		case "244563_3":
			task3 = object
		}
	}
	if task1 == nil || task2 == nil || task3 == nil {
		t.Fatal("array T2 objects were not produced")
	}
	if task1.LegacyShouldSend || task1.ShadowShouldSend {
		t.Fatalf("array task-1 should be cooldown suppressed: %#v", *task1)
	}
	if task1.ProjectedSend || task1.ProjectedState != "active" {
		t.Fatalf("array task-1 projected state should remain active without another send: %#v", *task1)
	}
	if !task2.LegacyShouldSend || !task2.ShadowShouldSend || !task2.ProjectedSend || task2.ProjectedState != "firing" {
		t.Fatalf("array task-2 should be independently eligible: %#v", *task2)
	}
	if task1.DedupKey == task2.DedupKey {
		t.Fatalf("array task-level dedup keys must be independent: task1=%q task2=%q", task1.DedupKey, task2.DedupKey)
	}
	if task3.RuleMatched || task3.LegacyShouldSend || task3.ShadowShouldSend {
		t.Fatalf("array task-3 should remain normal: %#v", *task3)
	}
	if len(two.Notification) != 1 {
		t.Fatal("array notification grouping plan missing")
	}
	group := two.Notification[0]
	if group.Mismatch {
		t.Fatalf("array notification grouping mismatch: %#v", group)
	}
	if len(group.Legacy.IncludedObjects) != 1 || len(group.Shadow.IncludedObjects) != 1 || group.Legacy.IncludedObjects[0] != task2.Object || group.Shadow.IncludedObjects[0] != task2.Object {
		t.Fatalf("array notification plan must contain only independently eligible task-2: %#v", group)
	}
}

func assertOverloadedLifecycle(t *testing.T, steps []replayStep) {
	t.Helper()
	if len(steps) != 8 {
		t.Fatalf("overloaded lifecycle steps=%d", len(steps))
	}
	if steps[1].Objects[0].RuleMatched {
		t.Fatalf("overloaded 1795s fired before duration boundary: %#v", steps[1].Objects[0])
	}
	if !steps[2].Objects[0].RuleMatched || !steps[2].Objects[0].LegacyShouldSend || !steps[2].Objects[0].ShadowShouldSend {
		t.Fatalf("overloaded 1800s did not fire at duration boundary: %#v", steps[2].Objects[0])
	}
	if !steps[3].Objects[0].RuleMatched {
		t.Fatalf("overloaded 1805s did not fire: %#v", steps[3].Objects[0])
	}
	if steps[2].Objects[0].ProjectedState != "firing" || steps[3].Objects[0].ProjectedState != "active" {
		t.Fatalf("overloaded projected state did not retain the notified lifecycle: %#v / %#v", steps[2].Objects[0], steps[3].Objects[0])
	}
	if steps[4].Objects[0].ShadowState != "rearmed" {
		t.Fatalf("overloaded recovery did not rearm: %#v", steps[4].Objects[0])
	}
	if steps[5].Objects[0].RuleMatched || steps[6].Objects[0].RuleMatched {
		t.Fatalf("overloaded gap did not reset duration: %#v / %#v", steps[5].Objects[0], steps[6].Objects[0])
	}
	if !steps[7].Objects[0].LegacyShouldSend || !steps[7].Objects[0].ShadowShouldSend {
		t.Fatalf("overloaded did not refire after cooldown: %#v", steps[7].Objects[0])
	}
}
