package jobs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"
	extensionruntime "ops-platform/backend/internal/extensions/runtime"
	"ops-platform/backend/internal/models"
)

// evaluateConfiguredExtension is the public scheduler bridge for the common
// Extension Platform. It deliberately uses the existing Provider/Engine
// contracts and the public database adapters; notification delivery remains
// disabled until a deployment explicitly configures it.
func evaluateConfiguredExtension(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	extensionKey := strings.TrimSpace(taskConfigString(config, "extension_key"))
	if extensionKey == "" {
		return taskRunResult{}, fmt.Errorf("extension_key is required")
	}
	if _, ok := builtin.PublicProviderRegistry().Get(extensionKey); !ok {
		return taskRunResult{}, fmt.Errorf("public extension provider not found: %s", extensionKey)
	}
	runtime := extensionruntime.New(database.DB)
	// Existing installations may retain an older task file with notification
	// enabled. The public runtime intentionally has no private notification
	// sender; keep evaluation/state observation working while suppressing only
	// the unavailable delivery path.
	evaluationConfig, notificationSuppressed := suppressUnavailableExtensionNotifications(config, runtime.Notifications != nil)
	request := extensions.EvaluationRequest{
		ExtensionKey: extensionKey,
		Config:       evaluationConfig,
		Runtime:      runtime,
		Now:          time.Now().UTC(),
	}
	report, err := extensions.NewEngine(builtin.PublicProviderRegistry(), runtime).EvaluateAndNotify(ctx, request)
	if err != nil {
		return taskRunResult{}, err
	}
	details := models.JSONB{
		"extension_key":           extensionKey,
		"findings":                report.Findings,
		"eligible":                report.Eligible,
		"sent":                    report.Sent,
		"failed":                  report.Failed,
		"quality":                 report.Quality,
		"notification_suppressed": notificationSuppressed,
	}
	return taskRunResult{
		Message: fmt.Sprintf("extension=%s findings=%d eligible=%d sent=%d failed=%d", extensionKey, report.Findings, report.Eligible, report.Sent, report.Failed),
		Details: details,
	}, nil
}

func suppressUnavailableExtensionNotifications(config models.JSONB, senderAvailable bool) (models.JSONB, bool) {
	if senderAvailable {
		return config, false
	}
	policy := cloneExtensionTaskConfig(taskSection(config, "policy"))
	policy["notification_enabled"] = false
	evaluationConfig := cloneExtensionTaskConfig(config)
	evaluationConfig["policy"] = policy
	return evaluationConfig, true
}
