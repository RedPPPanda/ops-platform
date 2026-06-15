package jobs

import (
	"context"
	"fmt"

	"ops-platform/backend/internal/api"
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
	result, err := api.EvaluateAlertRulesNow(ctx, options)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{
		Message: fmt.Sprintf("evaluated=%d firing=%d resolved=%d errors=%d", result.Evaluated, result.Firing, result.Resolved, result.Errors),
	}, nil
}
