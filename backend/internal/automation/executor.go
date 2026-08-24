package automation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const maxNodesPerExecution = 200

const defaultJobHealthMaxDataAge = 5 * time.Minute

type Executor struct {
	repository  *Repository
	integration Integration
	now         func() time.Time
}

type RunDetail struct {
	Run   models.AutomationWorkflowRun       `json:"run"`
	Steps []models.AutomationWorkflowStepRun `json:"steps"`
}

type nodeResult struct {
	Route        string
	Output       models.JSONB
	WaitingUntil *time.Time
	FinalStatus  string
}

func NewExecutor(repository *Repository, integrations ...Integration) *Executor {
	executor := &Executor{repository: repository, now: time.Now}
	if len(integrations) > 0 {
		executor.integration = integrations[0]
	}
	return executor
}

func (executor *Executor) Start(workflowID uint, triggerType, idempotencyKey string, input models.JSONB) (*RunDetail, bool, error) {
	workflow, version, err := executor.repository.FindPublishedWorkflow(workflowID)
	if err != nil {
		return nil, false, err
	}
	if workflow == nil || version == nil {
		return nil, false, fmt.Errorf("enabled published workflow not found")
	}
	idempotencyKey = strings.TrimSpace(idempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey, err = randomIdempotencyKey()
		if err != nil {
			return nil, false, err
		}
	} else if existing, findErr := executor.repository.FindRunByIdempotencyKey(idempotencyKey); findErr != nil {
		return nil, false, findErr
	} else if existing != nil {
		detail, detailErr := executor.Detail(existing.ID)
		return detail, true, detailErr
	}
	definition, err := DecodeDefinition(version.Definition)
	if err != nil {
		return nil, false, err
	}
	entry, err := entryNode(definition)
	if err != nil {
		return nil, false, err
	}
	now := executor.now()
	run := &models.AutomationWorkflowRun{
		WorkflowID: workflow.ID, WorkflowVersionID: version.ID, Status: "pending",
		TriggerType: strings.TrimSpace(triggerType), IdempotencyKey: idempotencyKey,
		CurrentNodeID: entry.ID, Input: cloneJSONB(input), Context: models.JSONB{}, StartedAt: &now,
	}
	if run.TriggerType == "" {
		run.TriggerType = "manual"
	}
	if err := executor.repository.CreateRun(run); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			existing, findErr := executor.repository.FindRunByIdempotencyKey(idempotencyKey)
			if findErr == nil && existing != nil {
				detail, detailErr := executor.Detail(existing.ID)
				return detail, true, detailErr
			}
		}
		return nil, false, err
	}
	if err := executor.execute(run, definition); err != nil {
		return nil, false, err
	}
	detail, err := executor.Detail(run.ID)
	return detail, false, err
}

func (executor *Executor) Resume(runID uint) (*RunDetail, error) {
	run, err := executor.repository.FindRun(runID)
	if err != nil || run == nil {
		return nil, err
	}
	if run.Status != "waiting" && run.Status != "pending" {
		return executor.Detail(run.ID)
	}
	allowed, err := executor.workflowExecutionAllowed(run.WorkflowID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		if err := executor.repository.CancelNonTerminalRuns(run.WorkflowID, "cancelled because workflow is disabled or archived", executor.now()); err != nil {
			return nil, err
		}
		return executor.Detail(run.ID)
	}
	if run.WaitingUntil != nil && run.WaitingUntil.After(executor.now()) {
		return executor.Detail(run.ID)
	}
	var version models.AutomationWorkflowVersion
	if err := executor.repository.db.First(&version, run.WorkflowVersionID).Error; err != nil {
		return nil, err
	}
	definition, err := DecodeDefinition(version.Definition)
	if err != nil {
		return nil, err
	}
	if err := executor.completeWaitingStep(run, definition); err != nil {
		return nil, err
	}
	if err := executor.execute(run, definition); err != nil {
		return nil, err
	}
	return executor.Detail(run.ID)
}

func (executor *Executor) ResumeDue(limit int) (int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	runs, err := executor.repository.ListDueWaitingRuns(executor.now(), limit)
	if err != nil {
		return 0, err
	}
	completed := 0
	for _, run := range runs {
		if _, err := executor.Resume(run.ID); err != nil {
			return completed, err
		}
		completed++
	}
	return completed, nil
}

// FlushNotificationBatches delivers due recipient digests.  Claiming changes a
// batch to sending first, so concurrent workers cannot produce a duplicate.
func (executor *Executor) FlushNotificationBatches(limit int) (int, error) {
	if executor.integration == nil {
		return 0, fmt.Errorf("notification integration is not configured")
	}
	batches, err := executor.repository.ClaimDueNotificationBatches(executor.now(), limit)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, batch := range batches {
		request, requestErr := notificationBatchRequest(batch)
		var output models.JSONB
		if requestErr == nil {
			output, requestErr = executor.integration.SendNotification(context.Background(), request)
		}
		if requestErr != nil {
			// Keep the batch durable. The notification integration uses the batch
			// ID as its idempotency key, so a retry cannot duplicate a confirmed send.
			if retryErr := executor.repository.RetryNotificationBatch(batch.ID, executor.now().Add(time.Minute)); retryErr != nil {
				return sent, retryErr
			}
			continue
		}
		deliveryID, _ := positiveUintValue(output["delivery_id"])
		if cooldownErr := executor.repository.RecordNotificationBatchCooldowns(batch, deliveryID, executor.now()); cooldownErr != nil {
			if retryErr := executor.repository.RetryNotificationBatch(batch.ID, executor.now().Add(time.Minute)); retryErr != nil {
				return sent, retryErr
			}
			continue
		}
		if completeErr := executor.repository.CompleteNotificationBatch(batch.ID); completeErr != nil {
			return sent, completeErr
		}
		sent++
	}
	return sent, nil
}

func (executor *Executor) Detail(runID uint) (*RunDetail, error) {
	run, err := executor.repository.FindRun(runID)
	if err != nil || run == nil {
		return nil, err
	}
	steps, err := executor.repository.ListStepRuns(runID)
	if err != nil {
		return nil, err
	}
	return &RunDetail{Run: *run, Steps: steps}, nil
}

func (executor *Executor) Cancel(runID uint) (*RunDetail, error) {
	run, err := executor.repository.FindRun(runID)
	if err != nil || run == nil {
		return nil, err
	}
	if isTerminalRunStatus(run.Status) {
		return executor.Detail(run.ID)
	}
	now := executor.now()
	step, err := executor.repository.FindLatestStepRun(run.ID, run.CurrentNodeID)
	if err != nil {
		return nil, err
	}
	if step != nil && (step.Status == "pending" || step.Status == "running" || step.Status == "waiting") {
		step.Status, step.FinishedAt, step.WaitingUntil = "cancelled", &now, nil
		if err := executor.repository.SaveStepRun(step); err != nil {
			return nil, err
		}
	}
	run.Status, run.FinishedAt, run.WaitingUntil, run.Error = "cancelled", &now, nil, "cancelled by operator"
	if err := executor.repository.SaveRun(run); err != nil {
		return nil, err
	}
	return executor.Detail(run.ID)
}

func (executor *Executor) Retry(runID uint) (*RunDetail, error) {
	run, err := executor.repository.FindRun(runID)
	if err != nil || run == nil {
		return nil, err
	}
	if run.Status != "failed" && run.Status != "timed_out" && run.Status != "cancelled" {
		return nil, fmt.Errorf("only failed, timed out or cancelled runs can be retried")
	}
	detail, _, err := executor.Start(run.WorkflowID, "retry", "", cloneJSONB(run.Input))
	return detail, err
}

func (executor *Executor) execute(run *models.AutomationWorkflowRun, definition Definition) error {
	nodes := definitionNodeMap(definition)
	for count := 0; count < maxNodesPerExecution; count++ {
		cancelled, err := executor.runWasCancelled(run)
		if err != nil || cancelled {
			return err
		}
		node, ok := nodes[run.CurrentNodeID]
		if !ok {
			return executor.failRun(run, "current node not found: "+run.CurrentNodeID)
		}
		run.Status = "running"
		run.WaitingUntil = nil
		if err := executor.repository.SaveRun(run); err != nil {
			return err
		}
		result, err := executor.executeNode(run, node)
		if err != nil {
			return executor.failRun(run, err.Error())
		}
		cancelled, err = executor.runWasCancelled(run)
		if err != nil || cancelled {
			return err
		}
		if result.WaitingUntil != nil {
			run.Status = "waiting"
			run.WaitingUntil = result.WaitingUntil
			return executor.repository.SaveRun(run)
		}
		if result.FinalStatus != "" {
			return executor.finishRun(run, result.FinalStatus, result.Output, "")
		}
		next, ok := nextNode(definition, node.ID, result.Route)
		if !ok {
			return executor.failRun(run, fmt.Sprintf("node %s has no %s route", node.ID, result.Route))
		}
		run.CurrentNodeID = next
	}
	return executor.failRun(run, "execution node limit exceeded")
}

func (executor *Executor) runWasCancelled(run *models.AutomationWorkflowRun) (bool, error) {
	persisted, err := executor.repository.FindRun(run.ID)
	if err != nil {
		return false, err
	}
	if persisted != nil && persisted.Status == "cancelled" {
		*run = *persisted
		return true, nil
	}
	allowed, err := executor.workflowExecutionAllowed(run.WorkflowID)
	if err != nil {
		return false, err
	}
	if !allowed {
		if err := executor.repository.CancelNonTerminalRuns(run.WorkflowID, "cancelled because workflow is disabled or archived", executor.now()); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func (executor *Executor) workflowExecutionAllowed(workflowID uint) (bool, error) {
	workflow, err := executor.repository.FindWorkflow(workflowID)
	if err != nil {
		return false, err
	}
	return workflow != nil && workflow.Enabled && !workflow.Archived, nil
}

func (executor *Executor) executeNode(run *models.AutomationWorkflowRun, node Node) (nodeResult, error) {
	maxAttempts := node.Retry.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 1
	}
	completedAttempts := 0
	if previous, err := executor.repository.FindLatestStepRun(run.ID, node.ID); err != nil {
		return nodeResult{}, err
	} else if previous != nil {
		completedAttempts = previous.Attempt
	}
	var lastErr error
	for attemptIndex := completedAttempts; attemptIndex < maxAttempts; attemptIndex++ {
		result, err := executor.executeNodeAttempt(run, node)
		if err == nil {
			return result, nil
		}
		lastErr = err
		if attemptIndex+1 < maxAttempts && node.Retry.BackoffSeconds > 0 {
			until := executor.now().Add(time.Duration(node.Retry.BackoffSeconds) * time.Second)
			return nodeResult{Route: "retry", WaitingUntil: &until}, nil
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("node retry limit exceeded: %s", node.ID)
	}
	return nodeResult{}, lastErr
}

func (executor *Executor) executeNodeAttempt(run *models.AutomationWorkflowRun, node Node) (nodeResult, error) {
	attempt := 1
	if previous, err := executor.repository.FindLatestStepRun(run.ID, node.ID); err != nil {
		return nodeResult{}, err
	} else if previous != nil {
		attempt = previous.Attempt + 1
	}
	now := executor.now()
	step := &models.AutomationWorkflowStepRun{WorkflowRunID: run.ID, NodeID: node.ID, NodeType: node.Type, Status: "running", Attempt: attempt, Input: cloneJSONB(run.Context), StartedAt: &now}
	if err := executor.repository.CreateStepRun(step); err != nil {
		return nodeResult{}, err
	}
	result, err := executor.handleNode(run, node)
	finished := executor.now()
	if err != nil {
		step.Status, step.Error, step.FinishedAt = "failed", err.Error(), &finished
		_ = executor.repository.SaveStepRun(step)
		return nodeResult{}, err
	}
	step.Output = cloneJSONB(result.Output)
	if result.WaitingUntil != nil {
		step.Status, step.WaitingUntil = "waiting", result.WaitingUntil
	} else {
		step.Status, step.FinishedAt = "succeeded", &finished
	}
	if err := executor.repository.SaveStepRun(step); err != nil {
		return nodeResult{}, err
	}
	if result.Output != nil {
		if run.Context == nil {
			run.Context = models.JSONB{}
		}
		run.Context[node.ID] = cloneJSONB(result.Output)
	}
	return result, nil
}

func (executor *Executor) handleNode(run *models.AutomationWorkflowRun, node Node) (nodeResult, error) {
	switch node.Type {
	case "manual_trigger", "job_health_trigger":
		return nodeResult{Route: "success", Output: cloneJSONB(run.Input)}, nil
	case "resolve_user_email":
		return executor.resolveUserEmail(run, node)
	case "load_job_context":
		return executor.loadJobContext(run, node)
	case "render_resource_chart":
		return executor.renderResourceChart(run, node)
	case "http_request":
		if executor.integration == nil {
			return nodeResult{}, fmt.Errorf("HTTP integration is not configured")
		}
		body, err := renderTemplateString(configStringValue(node.Config, "request_body"), run.Context)
		if err != nil {
			return nodeResult{}, err
		}
		timeoutSeconds := configIntValue(node.Config, "timeout_seconds", 10)
		output, err := executor.integration.ExecuteHTTPRequest(context.Background(), HTTPRequest{
			ConnectorKey: configStringValue(node.Config, "connector"), Operation: configStringValue(node.Config, "operation"),
			Body: body, TimeoutSeconds: timeoutSeconds,
		})
		if err != nil {
			return nodeResult{}, err
		}
		if field := configStringValue(node.Config, "success_field"); field != "" {
			responseBody, _ := output["body"].(map[string]any)
			if responseBody == nil {
				if typed, ok := output["body"].(models.JSONB); ok {
					responseBody = typed
				}
			}
			if succeeded, exists := responseBody[field].(bool); exists && !succeeded {
				return nodeResult{Route: "not_found", Output: output}, nil
			}
		}
		return nodeResult{Route: "success", Output: output}, nil
	case "condition":
		matched, err := evaluateCondition(configStringValue(node.Config, "expression"), run.Context)
		if err != nil {
			return nodeResult{}, err
		}
		return nodeResult{Route: strconv.FormatBool(matched), Output: models.JSONB{"matched": matched}}, nil
	case "delay":
		seconds, err := configPositiveInt(node.Config, "seconds")
		if err != nil {
			return nodeResult{}, err
		}
		until := executor.now().Add(time.Duration(seconds) * time.Second)
		return nodeResult{Route: "success", WaitingUntil: &until}, nil
	case "render_template":
		render := renderTemplateString
		if configBoolValue(node.Config, "escape_html") {
			render = renderHTMLTemplateString
		}
		subject, err := render(configStringValue(node.Config, "subject_template"), run.Context)
		if err != nil {
			return nodeResult{}, err
		}
		content, err := render(configStringValue(node.Config, "content_template"), run.Context)
		if err != nil {
			return nodeResult{}, err
		}
		return nodeResult{Route: "success", Output: models.JSONB{"subject": subject, "content": content}}, nil
	case "send_notification":
		if jobHealthRunRequiresEligibilityCheck(run) {
			eligible, reason, err := executor.jobHealthNotificationEligible(run, nil)
			if err != nil {
				return nodeResult{}, err
			}
			if !eligible {
				return nodeResult{FinalStatus: "skipped", Output: models.JSONB{"skip_reason": reason}}, nil
			}
		}
		if executor.integration == nil {
			return nodeResult{}, fmt.Errorf("notification integration is not configured")
		}
		recipient, err := renderValue(configStringValue(node.Config, "recipient"), run.Context)
		if err != nil {
			return nodeResult{}, err
		}
		subject, err := renderValue(configStringValue(node.Config, "subject"), run.Context)
		if err != nil {
			return nodeResult{}, err
		}
		content, err := renderValue(configStringValue(node.Config, "content"), run.Context)
		if err != nil {
			return nodeResult{}, err
		}
		inlineImages := []InlineImage{}
		if expression := configStringValue(node.Config, "inline_image_data"); expression != "" {
			data, renderErr := renderValue(expression, run.Context)
			if renderErr != nil {
				return nodeResult{}, renderErr
			}
			inlineImages = []InlineImage{{ContentID: configStringValue(node.Config, "inline_image_cid"), Filename: configStringValue(node.Config, "inline_image_filename"), MimeType: "image/png", Data: data}}
		}
		aggregation := notificationAggregationFromNode(node)
		if aggregation.Enabled {
			idempotencyKey, keyErr := notificationIdempotencyKey(run, node)
			if keyErr != nil {
				return nodeResult{}, keyErr
			}
			interval := notificationRepeatIntervalSeconds(node)
			if suppressed, suppressErr := executor.repository.NotificationSuppressed(idempotencyKey, interval, executor.now()); suppressErr != nil {
				return nodeResult{}, suppressErr
			} else if suppressed {
				return nodeResult{FinalStatus: "skipped", Output: models.JSONB{"skip_reason": "notification is within its repeat interval"}}, nil
			}
			groupKey := aggregation.GroupKey
			if groupKey == "" {
				groupKey = recipient
			} else if groupKey, err = renderValue(groupKey, run.Context); err != nil {
				return nodeResult{}, err
			}
			if strings.TrimSpace(groupKey) == "" {
				return nodeResult{}, fmt.Errorf("aggregation.group_key must resolve to a non-empty value")
			}
			itemContent, renderErr := notificationBatchItemContent(aggregation.ItemTemplate, content, run.Context, strings.Contains(strings.ToLower(configStringValue(node.Config, "content_type")), "text/html"))
			if renderErr != nil {
				return nodeResult{}, renderErr
			}
			now := executor.now()
			item := models.JSONB{"content": itemContent, "item_key": idempotencyKey, "cooldown_key": idempotencyKey, "repeat_interval_seconds": interval}
			if aggregation.IncludeInlineImages && len(inlineImages) > 0 {
				item["inline_images"] = inlineImages
			}
			batch := &models.AutomationNotificationBatch{
				BatchKey: notificationBatchKey(run.WorkflowID, node.ID, configStringValue(node.Config, "channel_key"), groupKey), WorkflowID: run.WorkflowID, NodeID: node.ID,
				ChannelKey: configStringValue(node.Config, "channel_key"), Recipient: recipient, Subject: subject, ContentType: configStringValue(node.Config, "content_type"),
				Items: models.JSONB{"items": []any{item}}, FirstQueuedAt: now, WaitingUntil: now.Add(notificationAggregationDelay(aggregation)),
				WaitCycles: 1, MaxWaitCycles: aggregation.MaxWaitCycles, Status: "pending",
			}
			queued, queueErr := executor.repository.QueueNotificationBatch(batch, notificationAggregationDelay(aggregation), now)
			if queueErr != nil {
				return nodeResult{}, queueErr
			}
			return nodeResult{Route: "success", Output: models.JSONB{"status": "queued", "batch_id": queued.ID, "batch_size": len(notificationBatchUniqueItems(notificationBatchItems(queued.Items))), "waiting_until": queued.WaitingUntil.Format(time.RFC3339), "wait_cycles": queued.WaitCycles, "max_wait_cycles": queued.MaxWaitCycles}}, nil
		}
		idempotencyKey, err := notificationIdempotencyKey(run, node)
		if err != nil {
			return nodeResult{}, err
		}
		request := NotificationRequest{
			ChannelKey: configStringValue(node.Config, "channel_key"), Recipient: recipient,
			Subject: subject, Content: content, IdempotencyKey: idempotencyKey,
			CooldownKey:           idempotencyKey,
			RepeatIntervalSeconds: notificationRepeatIntervalSeconds(node), ContentType: configStringValue(node.Config, "content_type"),
		}
		request.InlineImages = inlineImages
		output, err := executor.integration.SendNotification(context.Background(), request)
		return nodeResult{Route: "success", Output: output}, err
	case "end":
		status := configStringValue(node.Config, "status")
		if status == "" {
			status = "succeeded"
		}
		return nodeResult{FinalStatus: status, Output: cloneJSONB(run.Context)}, nil
	default:
		return nodeResult{}, fmt.Errorf("node executor is not implemented: %s", node.Type)
	}
}

func (executor *Executor) loadJobContext(run *models.AutomationWorkflowRun, node Node) (nodeResult, error) {
	jobID, err := renderValue(configStringValue(node.Config, "job_id"), run.Context)
	if err != nil {
		return nodeResult{}, err
	}
	clusterText, err := renderValue(configStringValue(node.Config, "cluster_id"), run.Context)
	if err != nil {
		return nodeResult{}, err
	}
	clusterID, err := strconv.ParseUint(clusterText, 10, 64)
	if err != nil || clusterID == 0 {
		return nodeResult{}, fmt.Errorf("cluster_id must resolve to a positive integer")
	}
	var job models.JobCurrent
	err = executor.repository.db.Preload("Cluster").Where("cluster_id = ? AND job_id = ?", clusterID, jobID).First(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nodeResult{Route: "not_found", Output: models.JSONB{"job_id": jobID, "cluster_id": clusterID}}, nil
	}
	if err != nil {
		return nodeResult{}, err
	}
	if jobHealthRunRequiresEligibilityCheck(run) {
		eligible, reason, checkErr := executor.jobHealthNotificationEligible(run, &job)
		if checkErr != nil {
			return nodeResult{}, checkErr
		}
		if !eligible {
			return nodeResult{Route: "not_found", Output: models.JSONB{"job_id": jobID, "cluster_id": clusterID, "skip_reason": reason}}, nil
		}
	}
	encoded, err := json.Marshal(job)
	if err != nil {
		return nodeResult{}, err
	}
	var jobData map[string]any
	if err := json.Unmarshal(encoded, &jobData); err != nil {
		return nodeResult{}, err
	}
	jobData["workdir"] = jobWorkdir(job)
	noticeHealth := job.Health
	if ruleKey, ok := contextValue(run.Context, "trigger.alert_rule_key"); ok {
		switch strings.TrimSpace(fmt.Sprint(ruleKey)) {
		case "job-health-idle-window-ratio":
			noticeHealth = "idle"
		case "job-health-overloaded-sustained":
			noticeHealth = "overloaded"
		}
	}
	noticeJob := job
	noticeJob.Health = noticeHealth
	noticeTitle, noticeSummary, noticeReason := jobResourceNotice(noticeJob)
	windowEnd := executor.now()
	if observedAt, ok := contextValue(run.Context, "trigger.observed_at"); ok {
		parsed, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(fmt.Sprint(observedAt)))
		if parseErr != nil {
			return nodeResult{}, fmt.Errorf("trigger observed_at must be RFC3339: %w", parseErr)
		}
		windowEnd = parsed
	}
	resourceUsage, err := executor.jobResourceUsageSummary(job, noticeHealth, windowEnd)
	if err != nil {
		return nodeResult{}, err
	}
	return nodeResult{Route: "success", Output: models.JSONB{
		"job": jobData, "user": job.User, "cluster": jobData["cluster"],
		"notice_title": noticeTitle, "notice_summary": noticeSummary, "notice_reason": noticeReason,
		"resource_usage": resourceUsage,
	}}, nil
}

func jobHealthRunRequiresEligibilityCheck(run *models.AutomationWorkflowRun) bool {
	if run == nil {
		return false
	}
	if run.TriggerType == "alert_event" {
		return true
	}
	return run.TriggerType == "retry" && strings.EqualFold(strings.TrimSpace(fmt.Sprint(run.Input["event_type"])), "alert_firing")
}

func (executor *Executor) jobHealthNotificationEligible(run *models.AutomationWorkflowRun, loadedJob *models.JobCurrent) (bool, string, error) {
	alertEventID, ok := positiveUintValue(run.Input["alert_event_id"])
	if !ok {
		return false, "alert event identity is missing", nil
	}
	var event models.AlertEvent
	if err := executor.repository.db.First(&event, alertEventID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, "alert event no longer exists", nil
		}
		return false, "", err
	}
	if eligible, reason := jobHealthAlertEligibility(event); !eligible {
		return false, reason, nil
	}
	job := loadedJob
	if job == nil {
		jobID := strings.TrimSpace(fmt.Sprint(run.Input["job_id"]))
		clusterID, validCluster := positiveUintValue(run.Input["cluster_id"])
		if jobID == "" || jobID == "<nil>" || !validCluster {
			return false, "job identity is missing", nil
		}
		var current models.JobCurrent
		if err := executor.repository.db.Where("cluster_id = ? AND job_id = ?", clusterID, jobID).First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return false, "job is no longer current", nil
			}
			return false, "", err
		}
		job = &current
	}
	return jobHealthCurrentEligibility(*job, executor.now(), defaultJobHealthMaxDataAge)
}

func jobHealthAlertEligibility(event models.AlertEvent) (bool, string) {
	if event.Status != "firing" || event.ResolvedAt != nil {
		return false, "alert event is no longer firing"
	}
	return true, ""
}

func jobHealthCurrentEligibility(job models.JobCurrent, now time.Time, maxAge time.Duration) (bool, string, error) {
	if !job.Active || job.Terminal {
		return false, "job is no longer active", nil
	}
	if job.LastSeenAt.IsZero() {
		return false, "job freshness is unknown", nil
	}
	if maxAge > 0 && now.Sub(job.LastSeenAt) > maxAge {
		return false, "job data is stale", nil
	}
	return true, "", nil
}

func positiveUintValue(value any) (uint, bool) {
	parsed, err := strconv.ParseUint(strings.TrimSpace(fmt.Sprint(value)), 10, 64)
	return uint(parsed), err == nil && parsed > 0
}

type jobResourceUsageWindow struct {
	Samples              int
	AverageCPU           *float64
	PeakCPU              *float64
	AverageGPUPercentage *float64
	AverageGPUProcesses  *float64
}

func (executor *Executor) jobResourceUsageSummary(job models.JobCurrent, health string, windowEnd time.Time) (string, error) {
	window := jobResourceUsageWindow{}
	duration := 6 * time.Hour
	windowLabel := "过去 6 小时"
	if health == "overloaded" || health == "overrun" {
		duration = 30 * time.Minute
		windowLabel = "告警前连续 30 分钟"
	}
	err := executor.repository.db.Table("job_history_samples").
		Select(`COUNT(id) AS samples,
			AVG(cpu) AS average_cpu,
			MAX(cpu) AS peak_cpu,
			AVG(gpu_usage_percent) FILTER (WHERE gpu_usage_percent IS NOT NULL) AS average_gpu_percentage,
			AVG(gpu_processes) AS average_gpu_processes`).
		Where("cluster_id = ? AND job_id = ? AND upper(state) IN ? AND observed_at > ? AND observed_at <= ?",
			job.ClusterID, job.JobID, []string{"RUNNING", "COMPLETING"}, windowEnd.Add(-duration), windowEnd).
		Scan(&window).Error
	if err != nil {
		return "", err
	}
	return formatJobResourceUsageWindow(job, window, windowLabel, duration == 30*time.Minute), nil
}

func formatJobResourceUsage(job models.JobCurrent, window jobResourceUsageWindow) string {
	return formatJobResourceUsageWindow(job, window, "过去 6 小时", false)
}

func formatJobResourceUsageWindow(job models.JobCurrent, window jobResourceUsageWindow, windowLabel string, includePeak bool) string {
	if window.Samples == 0 {
		return windowLabel + "暂无完整的资源使用数据。"
	}
	lines := []string{}
	if job.AllocatedCPU != nil && *job.AllocatedCPU > 0 && window.AverageCPU != nil {
		lines = append(lines,
			fmt.Sprintf("- 申请 CPU：%.1f 个核心", *job.AllocatedCPU),
			fmt.Sprintf("- %s平均 CPU 使用：%.1f 个核心（约为申请量的 %.1f%%）", windowLabel, *window.AverageCPU, *window.AverageCPU / *job.AllocatedCPU * 100),
		)
		if includePeak && window.PeakCPU != nil {
			lines = append(lines, fmt.Sprintf("- %s峰值 CPU 使用：%.1f 个核心（约为申请量的 %.1f%%）", windowLabel, *window.PeakCPU, *window.PeakCPU / *job.AllocatedCPU * 100))
		}
	}
	if job.AllocatedGPU != nil && *job.AllocatedGPU > 0 {
		lines = append(lines, fmt.Sprintf("- 申请 GPU：%.0f 张", *job.AllocatedGPU))
		if window.AverageGPUPercentage != nil {
			lines = append(lines, fmt.Sprintf("- %s平均 GPU 利用率：%.1f%%", windowLabel, *window.AverageGPUPercentage))
		} else if window.AverageGPUProcesses != nil && *window.AverageGPUProcesses <= 0 {
			lines = append(lines, fmt.Sprintf("- %s未检测到 GPU 计算进程", windowLabel))
		} else {
			lines = append(lines, fmt.Sprintf("- %s暂无法关联作业级 GPU 利用率", windowLabel))
		}
		if window.AverageGPUProcesses != nil {
			lines = append(lines, fmt.Sprintf("- %s平均 GPU 计算进程数：%.1f", windowLabel, *window.AverageGPUProcesses))
		}
	}
	if len(lines) == 0 {
		return windowLabel + "的资源使用数据已记录，请结合任务实际运行情况关注。"
	}
	return strings.Join(lines, "\n")
}

func jobWorkdir(job models.JobCurrent) string {
	for _, source := range []models.JSONB{job.Values, job.Labels} {
		for _, key := range []string{"job.workdir", "workdir", "WorkDir"} {
			if value := strings.TrimSpace(fmt.Sprint(source[key])); value != "" && value != "<nil>" {
				return value
			}
		}
	}
	return "暂无数据"
}

func notificationIdempotencyKey(run *models.AutomationWorkflowRun, node Node) (string, error) {
	policy := configStringValue(node.Config, "delivery_policy")
	if policy != "once_per_key" && policy != "once_per_interval" {
		return fmt.Sprintf("automation:%d:%s", run.ID, node.ID), nil
	}
	keyTemplate := notificationCooldownKeyTemplate(node.Config)
	if keyTemplate == "" {
		keyTemplate = configStringValue(node.Config, "deduplication_key")
	}
	key, err := renderTemplateString(keyTemplate, run.Context)
	if err != nil {
		return "", err
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return "", fmt.Errorf("deduplication_key must resolve to a non-empty value")
	}
	if notificationCooldownKeyTemplate(node.Config) != "" {
		return "automation:cooldown:" + key, nil
	}
	return fmt.Sprintf("automation:%d:%s:%s", run.WorkflowID, node.ID, key), nil
}

func notificationCooldownKeyTemplate(config models.JSONB) string {
	raw, ok := config["cooldown_key"]
	if !ok || raw == nil {
		return ""
	}
	value := strings.TrimSpace(fmt.Sprint(raw))
	if value == "<nil>" {
		return ""
	}
	return value
}

func notificationRepeatIntervalSeconds(node Node) int {
	if configStringValue(node.Config, "delivery_policy") != "once_per_interval" {
		return 0
	}
	interval := configIntValue(node.Config, "repeat_interval_seconds", 7*24*60*60)
	if interval <= 0 {
		return 7 * 24 * 60 * 60
	}
	return interval
}

func jobResourceNotice(job models.JobCurrent) (string, string, string) {
	switch strings.ToLower(strings.TrimSpace(job.Health)) {
	case "idle":
		resource := "CPU"
		if job.AllocatedGPU != nil && *job.AllocatedGPU > 0 {
			resource = "CPU 和 GPU"
		}
		return "计算资源持续低利用",
			fmt.Sprintf("超算中心监控系统发现您的作业存在持续的计算资源低利用情况。过去 6 小时内，该作业有较长时间的 %s 利用率偏低，未充分使用已申请的计算资源，因此发送本次提醒。", resource),
			fmt.Sprintf("过去 6 小时内，该作业有较长时间的 %s 利用率偏低，未充分使用已申请的计算资源。", resource)
	case "gpu_low":
		return "GPU 资源利用偏低",
			"超算中心监控系统发现您的作业存在持续的 GPU 资源低利用情况。过去 6 小时内，该作业有较长时间的 GPU 利用率偏低，因此发送本次提醒。",
			"过去 6 小时内，该作业有较长时间的 GPU 利用率偏低，但 CPU 仍有使用。"
	case "overloaded", "overrun":
		reason := "系统已连续 30 分钟监测到该作业的 CPU 使用量高于申请量。"
		if job.AllocatedCPU != nil && *job.AllocatedCPU > 0 {
			reason = fmt.Sprintf("系统已连续 30 分钟监测到该作业的 CPU 使用量高于申请量；当前使用约 %.1f 个 CPU 核心，申请量为 %.1f 个 CPU 核心。", job.CPU, *job.AllocatedCPU)
		}
		return "CPU 资源使用超出申请量",
			"超算中心监控系统发现您的作业存在持续的 CPU 资源超额使用情况。该作业的 CPU 使用量已连续 30 分钟高于申请量，因此发送本次提醒。",
			reason
	default:
		return "作业资源使用需要关注",
			"超算中心监控系统发现您的作业资源使用状态持续异常，因此发送本次提醒。",
			"系统监测到该作业的资源使用状态出现异常变化。"
	}
}

func (executor *Executor) resolveUserEmail(run *models.AutomationWorkflowRun, node Node) (nodeResult, error) {
	username, err := renderValue(configStringValue(node.Config, "username"), run.Context)
	if err != nil {
		return nodeResult{}, err
	}
	source := configStringValue(node.Config, "source")
	if source == "connector" {
		if executor.integration == nil {
			return nodeResult{}, fmt.Errorf("automation integration is unavailable")
		}
		output, found, resolveErr := executor.integration.ResolveUserEmail(context.Background(), username, configStringValue(node.Config, "connector"))
		if resolveErr != nil {
			return nodeResult{}, resolveErr
		}
		if !found {
			return nodeResult{Route: "not_found", Output: models.JSONB{"username": username, "source": "connector"}}, nil
		}
		return nodeResult{Route: "success", Output: output}, nil
	}
	if source != "" && source != "local_mapping" {
		return nodeResult{}, fmt.Errorf("unsupported email source: %s", source)
	}
	var mapping models.UserEmailMapping
	err = executor.repository.db.Where("LOWER(username) = LOWER(?) AND enabled = ?", username, true).First(&mapping).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nodeResult{Route: "not_found", Output: models.JSONB{"username": username, "source": "local_mapping"}}, nil
	}
	if err != nil {
		return nodeResult{}, err
	}
	return nodeResult{Route: "success", Output: models.JSONB{"username": username, "email": mapping.Email, "source": "local_mapping"}}, nil
}

func (executor *Executor) completeWaitingStep(run *models.AutomationWorkflowRun, definition Definition) error {
	step, err := executor.repository.FindLatestStepRun(run.ID, run.CurrentNodeID)
	if err != nil {
		return err
	}
	if step == nil || step.Status != "waiting" {
		node, ok := definitionNodeMap(definition)[run.CurrentNodeID]
		if step != nil && ok && step.Status == "failed" && step.Attempt < node.Retry.MaxAttempts {
			run.Status, run.WaitingUntil = "pending", nil
			return executor.repository.SaveRun(run)
		}
		return executor.failRun(run, "waiting step not found")
	}
	now := executor.now()
	step.Status, step.FinishedAt, step.WaitingUntil = "succeeded", &now, nil
	if err := executor.repository.SaveStepRun(step); err != nil {
		return err
	}
	next, ok := nextNode(definition, run.CurrentNodeID, "success")
	if !ok {
		return executor.failRun(run, "waiting node has no success route")
	}
	run.CurrentNodeID, run.Status, run.WaitingUntil = next, "pending", nil
	return executor.repository.SaveRun(run)
}

func (executor *Executor) failRun(run *models.AutomationWorkflowRun, message string) error {
	return executor.finishRun(run, "failed", nil, message)
}

func (executor *Executor) finishRun(run *models.AutomationWorkflowRun, status string, output models.JSONB, message string) error {
	now := executor.now()
	run.Status, run.Error, run.FinishedAt, run.WaitingUntil = status, message, &now, nil
	if output != nil {
		run.Output = output
	}
	return executor.repository.SaveRun(run)
}

func randomIdempotencyKey() (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return "run_" + hex.EncodeToString(buffer), nil
}

func isTerminalRunStatus(status string) bool {
	switch status {
	case "succeeded", "failed", "skipped", "cancelled", "timed_out":
		return true
	default:
		return false
	}
}

func cloneJSONB(value models.JSONB) models.JSONB {
	result := models.JSONB{}
	for key, item := range value {
		result[key] = item
	}
	return result
}

func definitionNodeMap(definition Definition) map[string]Node {
	result := make(map[string]Node, len(definition.Nodes))
	for _, node := range definition.Nodes {
		result[node.ID] = node
	}
	return result
}

func entryNode(definition Definition) (Node, error) {
	incoming := map[string]bool{}
	for _, edge := range definition.Edges {
		incoming[edge.To] = true
	}
	for _, node := range definition.Nodes {
		if !incoming[node.ID] {
			return node, nil
		}
	}
	return Node{}, fmt.Errorf("workflow entry node not found")
}

func nextNode(definition Definition, current, route string) (string, bool) {
	for _, edge := range definition.Edges {
		if edge.From == current && edge.Route == route {
			return edge.To, true
		}
	}
	for _, edge := range definition.Edges {
		if edge.From == current && edge.Route == "" {
			return edge.To, true
		}
	}
	return "", false
}
