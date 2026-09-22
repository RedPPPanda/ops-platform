package jobs

import (
	"context"
	"fmt"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	extensionruntime "ops-platform/backend/internal/extensions/runtime"
	"ops-platform/backend/internal/models"
)

func evaluateAlertRules(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	source := taskSection(config, "source")
	query := taskSection(config, "query")
	policy := taskSection(config, "policy")
	options := api.AlertEvaluationOptions{
		EvaluatePromQL:   taskSectionBool(policy, "evaluate_promql_rules", true),
		EvaluateVariable: taskSectionBool(policy, "evaluate_variable_rules", true),
		ClusterCodes:     taskSectionStringSet(source, "cluster_codes"),
		DataSourceKeys:   taskSectionStringSet(source, "data_source_keys"),
		RuleKeys:         taskSectionStringSet(query, "rule_keys"),
		VariableKeys:     taskSectionStringSet(query, "variable_keys"),
	}
	// The general legacy evaluator remains responsible for all unrelated
	// alert rules, but it must relinquish Job Health's legacy rows as soon as
	// the Extension cutover owner is claimed. This is the legacy half of the
	// single-owner fence; the extension task has its own durable fence.
	control, found, controlErr := extensionruntime.CutoverControl(ctx, database.DB, extensionruntime.JobHealthCutoverExtensionKey)
	if controlErr != nil {
		return taskRunResult{}, fmt.Errorf("read job health cutover owner: %w", controlErr)
	}
	if found && control.StateOwner == extensions.CutoverOwnerExtension && control.Phase != extensions.CutoverPhaseLegacyActive {
		options.SkipJobHealthRules = true
	}
	result, err := api.EvaluateAlertRulesNow(ctx, options)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{
		Message: fmt.Sprintf("evaluated=%d firing=%d resolved=%d errors=%d", result.Evaluated, result.Firing, result.Resolved, result.Errors),
	}, nil
}
