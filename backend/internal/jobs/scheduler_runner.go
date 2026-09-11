package jobs

import (
	"context"
	"fmt"
	"log"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

func StartScheduler(ctx context.Context) {
	if err := recoverInterruptedScheduledTasks(time.Now()); err != nil {
		log.Printf("recover interrupted scheduled tasks failed: %v", err)
	}
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	runDueTasks(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runDueTasks(ctx)
		}
	}
}

// recoverInterruptedScheduledTasks closes leases owned by the previous
// backend process. The platform uses one scheduler process; after startup no
// in-memory task can legitimately own a persisted running row.
func recoverInterruptedScheduledTasks(now time.Time) error {
	return database.DB.Model(&models.ScheduledTaskState{}).
		Where("status = ? AND (last_finished_at IS NULL OR last_started_at IS NULL OR last_finished_at <= last_started_at)", "running").
		Updates(map[string]any{
			"status":           "failed",
			"last_finished_at": now,
			"last_error":       "task interrupted by backend restart",
			"fail_count":       gorm.Expr("fail_count + 1"),
		}).Error
}

func runDueTasks(ctx context.Context) {
	if err := syncScheduledTaskStateFromFile(); err != nil {
		log.Printf("sync scheduled tasks failed: %v", err)
		return
	}
	tasks, err := loadScheduledTaskViews()
	if err != nil {
		log.Printf("load scheduled tasks failed: %v", err)
		return
	}
	now := time.Now()
	for _, task := range tasks {
		if !task.Enabled {
			continue
		}
		// The database lease lets another process recover a task whose owner
		// disappeared. It must not make this process enqueue a duplicate while
		// the original goroutine is still alive.
		if _, running := runningTasks.Load(task.Key); running {
			continue
		}
		if task.IntervalSeconds < 30 {
			task.IntervalSeconds = 30
		}
		if scheduledTaskStillRunning(task, now) {
			continue
		}
		if task.LastStartedAt != nil && now.Sub(*task.LastStartedAt) < time.Duration(task.IntervalSeconds)*time.Second {
			continue
		}
		task := task
		go func() {
			if _, err := RunTask(ctx, task); err != nil {
				log.Printf("scheduled task %s failed: %v", task.Key, err)
			}
		}()
	}
}

func scheduledTaskStillRunning(task ScheduledTaskView, now time.Time) bool {
	if task.Status != "running" || task.LastStartedAt == nil {
		return false
	}
	if task.LastFinishedAt != nil && task.LastFinishedAt.After(*task.LastStartedAt) {
		return false
	}
	return now.Sub(*task.LastStartedAt) < scheduledTaskRunningLease(task)
}

func scheduledTaskRunningLease(task ScheduledTaskView) time.Duration {
	policy := taskSection(task.Config, "policy")
	maxRunSeconds := taskSectionInt(policy, "max_run_seconds", 0)
	if maxRunSeconds <= 0 {
		maxRunSeconds = task.IntervalSeconds * 3
	}
	if maxRunSeconds < 300 {
		maxRunSeconds = 300
	}
	if maxRunSeconds > 21600 {
		maxRunSeconds = 21600
	}
	return time.Duration(maxRunSeconds) * time.Second
}

func RunTask(ctx context.Context, task ScheduledTaskView) (taskRunResult, error) {
	if _, loaded := runningTasks.LoadOrStore(task.Key, struct{}{}); loaded {
		return taskRunResult{}, fmt.Errorf("task is already running")
	}
	defer runningTasks.Delete(task.Key)
	runCtx, cancel := context.WithTimeout(ctx, scheduledTaskRunningLease(task))
	defer cancel()

	startedAt := time.Now()
	runCtx = jobmonitoring.WithEvaluationTime(runCtx, startedAt)
	_ = database.DB.Model(&models.ScheduledTaskState{}).Where("key = ?", task.Key).Updates(map[string]any{
		"status":          "running",
		"last_started_at": &startedAt,
		"last_error":      "",
	}).Error

	result, err := taskRunResult{}, validateTaskDependencies(task)
	if err == nil {
		result, err = executeTask(runCtx, task)
	}
	if err == nil && runCtx.Err() != nil {
		err = runCtx.Err()
	}
	if err != nil && runCtx.Err() == context.DeadlineExceeded {
		err = fmt.Errorf("task exceeded maximum runtime %s: %w", scheduledTaskRunningLease(task), err)
	}
	finishedAt := time.Now()
	updates := map[string]any{
		"status":           "success",
		"last_finished_at": &finishedAt,
		"last_duration_ms": finishedAt.Sub(startedAt).Milliseconds(),
		"last_message":     truncateTaskMessage(result.Message),
		"run_count":        gorm.Expr("run_count + 1"),
	}
	if result.Status != "" {
		updates["status"] = result.Status
	}
	if err != nil {
		updates["status"] = "failed"
		updates["last_error"] = truncateTaskMessage(err.Error())
		updates["fail_count"] = gorm.Expr("fail_count + 1")
	}
	_ = database.DB.Model(&models.ScheduledTaskState{}).Where("key = ?", task.Key).Updates(updates).Error
	return result, err
}

func executeTask(ctx context.Context, task ScheduledTaskView) (taskRunResult, error) {
	switch task.Type {
	case TaskPrometheusStatusSync:
		return syncPrometheusStatus(ctx, task.Config)
	case TaskMonitoringCacheWarm:
		return warmMonitoringCache(ctx, task.Config)
	case TaskPlatformVariableSample:
		return samplePlatformVariables(ctx, task.Config)
	case TaskPlatformVariableMaint:
		return maintainPlatformVariables(ctx, task.Config)
	case TaskJobMonitoringArchive:
		return archiveJobMonitoring(ctx, task.Config)
	case TaskJobAccountingArchive:
		return archiveJobAccounting(ctx, task.Config)
	case TaskJobHistoryBackfill:
		return backfillJobHistory(ctx, task.Config)
	case TaskJobArchiveCleanup:
		return cleanupJobArchive(ctx, task.Config)
	case TaskStorageQuotaArchive:
		return archiveStorageQuotas(ctx, task.Config)
	case TaskUserLoginArchive:
		return archiveUserLogins(ctx, task.Config)
	case TaskAlertRuleEvaluation:
		return evaluateAlertRules(ctx, task.Config)
	case TaskAlertNotification:
		return dispatchAlertNotifications(ctx, task.Config)
	case TaskUserEmailSync:
		return syncUserEmails(ctx, task.Config)
	case TaskMonitorDefinitionDualRead:
		return runMonitorDefinitionDualRead(ctx, task.Config)
	case TaskMonitorDefinitionCollect:
		return runMonitorDefinitionCollect(ctx, task.Config)
	default:
		return taskRunResult{}, fmt.Errorf("unsupported task type: %s", task.Type)
	}
}
