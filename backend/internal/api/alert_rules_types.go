package api

import "ops-platform/backend/internal/models"

type AlertRuleRequest struct {
	Name          string       `json:"name" binding:"required"`
	Key           string       `json:"key" binding:"required"`
	RuleType      string       `json:"rule_type"`
	DataSourceKey string       `json:"data_source_key"`
	VariableKey   string       `json:"variable_key"`
	ScopeType     string       `json:"scope_type"`
	ClusterCode   string       `json:"cluster_code"`
	NodeHostname  string       `json:"node_hostname"`
	Selector      models.JSONB `json:"selector"`
	Query         string       `json:"query"`
	Operator      string       `json:"operator"`
	Threshold     float64      `json:"threshold"`
	ValueString   string       `json:"value_string"`
	ForSeconds    int          `json:"for_seconds"`
	GroupBy       models.JSONB `json:"group_by"`
	Severity      string       `json:"severity"`
	Unit          string       `json:"unit"`
	Limit         int          `json:"limit"`
	Priority      int          `json:"priority"`
	Enabled       *bool        `json:"enabled"`
	Description   string       `json:"description"`
}

type AlertEvaluationResult struct {
	Evaluated int `json:"evaluated"`
	Firing    int `json:"firing"`
	Resolved  int `json:"resolved"`
	Errors    int `json:"errors"`
}

type AlertEvaluationOptions struct {
	EvaluatePromQL   bool
	EvaluateVariable bool
	// SkipJobHealthRules is set by the scheduler while the Job Health
	// Extension owns the durable State namespace. The legacy evaluator still
	// runs for all other alert rules, but must not mutate Job Health
	// AlertEvent/AlertRuleState rows during the handover.
	SkipJobHealthRules bool
	ClusterCodes       map[string]struct{}
	DataSourceKeys     map[string]struct{}
	RuleKeys           map[string]struct{}
	VariableKeys       map[string]struct{}
}

func DefaultAlertEvaluationOptions() AlertEvaluationOptions {
	return AlertEvaluationOptions{
		EvaluatePromQL:   true,
		EvaluateVariable: true,
	}
}
