package extensions

import (
	"context"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestRuleEngineEvaluatesMinimalNumericConditionAndUsesSourceTimeForMaxAge(t *testing.T) {
	now := time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)
	observedAt := now.Add(30 * time.Minute)
	observations := []Observation{
		{
			ObjectType: "gpfs_user_quota", ObjectIdentity: ObjectIdentity{Key: "quota-1"}, MetricKey: "gpfs_usage_ratio", Value: 0.81,
			SourceTimestamp: now.Add(-5 * time.Minute), ObservedAt: observedAt, DataQuality: DataQuality{Status: DataQualityOK},
		},
		{
			ObjectType: "gpfs_user_quota", ObjectIdentity: ObjectIdentity{Key: "quota-2"}, MetricKey: "gpfs_usage_ratio", Value: 0.82,
			SourceTimestamp: now.Add(-20 * time.Minute), ObservedAt: now.Add(-19 * time.Minute), DataQuality: DataQuality{Status: DataQualityOK},
		},
	}
	result, err := NewRuleEngine().Evaluate(context.Background(), RuleEvaluationRequest{
		Rule: RuleDefinition{
			ContractVersion: ContractVersion, Key: "gpfs-80", Name: "GPFS >= 80%", ExtensionKey: "gpfs-storage-quota",
			ObjectType: "gpfs_user_quota", Enabled: true, MaxAgeSeconds: 900,
			Condition: RuleCondition{MetricKey: "gpfs_usage_ratio", Operator: ">=", Value: 0.8},
		},
		Observations: observations, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Matches) != 1 || result.Matches[0].ObjectIdentity.Key != "quota-1" {
		t.Fatalf("unexpected matches: %#v", result.Matches)
	}
	if result.Stats["stale"] != 1 {
		t.Fatalf("stale count = %#v, want 1", result.Stats["stale"])
	}
	if !result.Matches[0].ObservedAt.Equal(observedAt) {
		t.Fatalf("match observed_at = %s, want %s; evaluator must retain provider generation time", result.Matches[0].ObservedAt, observedAt)
	}
}

func TestRuleEngineGroupsMultiNodeRiskByObjectIdentity(t *testing.T) {
	now := time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)
	identity := ObjectIdentity{Key: "cluster=25/job_id=123", Fields: models.JSONB{"cluster_id": uint(25), "job_id": "123"}}
	observations := []Observation{
		{ObjectType: "slurm_job", ObjectIdentity: identity, MetricKey: "oom_risk_detected", Value: true, Dimensions: models.JSONB{"node": "cnode01"}, SourceTimestamp: now, ObservedAt: now, DataQuality: DataQuality{Status: DataQualityOK}},
		{ObjectType: "slurm_job", ObjectIdentity: identity, MetricKey: "oom_risk_detected", Value: true, Dimensions: models.JSONB{"node": "cnode02"}, SourceTimestamp: now.Add(time.Minute), ObservedAt: now.Add(time.Minute), DataQuality: DataQuality{Status: DataQualityOK}},
	}
	result, err := NewRuleEngine().Evaluate(context.Background(), RuleEvaluationRequest{
		Rule: RuleDefinition{
			ContractVersion: ContractVersion, Key: "oom-risk", Name: "OOM risk", ExtensionKey: "slurm-oom-risk",
			ObjectType: "slurm_job", Enabled: true, Condition: RuleCondition{MetricKey: "oom_risk_detected", Operator: "==", Value: true},
		},
		Observations: observations, Now: now.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Matches) != 1 || len(result.Matches[0].Observations) != 2 {
		t.Fatalf("multi-node job was not grouped: %#v", result.Matches)
	}
}

func TestRuleEngineOOMConditionsRequireGrowthForecastAndRunningState(t *testing.T) {
	now := time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "oom-risk", Name: "OOM risk", ExtensionKey: "slurm-oom-risk",
		ObjectType: "slurm_job", Enabled: true, MaxAgeSeconds: 600,
		Conditions: []RuleCondition{
			{MetricKey: "job_state", Operator: "==", Value: "RUNNING"},
			{MetricKey: "node_memory_usage_percent", Operator: ">", Value: 60.0},
			{MetricKey: "oom_node_forecast_exceeds_available", Operator: "==", Value: true},
			{MetricKey: "oom_job_memory_growth_positive", Operator: "==", Value: true},
		},
	}
	observationsFor := func(jobID, state string, nodeUsage float64, forecast, growth bool) []Observation {
		identity := ObjectIdentity{Key: StableObjectKey("cluster=25/job=" + jobID), Fields: models.JSONB{"cluster_id": uint(25), "job_id": jobID, "user": "alice"}}
		observation := func(metricKey string, value any) Observation {
			return Observation{
				ObjectType: "slurm_job", ObjectIdentity: identity, MetricKey: metricKey, Value: value,
				SourceTimestamp: now, ObservedAt: now, DataQuality: DataQuality{Status: DataQualityOK},
			}
		}
		return []Observation{
			observation("job_state", state),
			observation("node_memory_usage_percent", nodeUsage),
			observation("oom_node_forecast_exceeds_available", forecast),
			observation("oom_job_memory_growth_positive", growth),
		}
	}
	cases := []struct {
		name string
		data []Observation
		want bool
	}{
		{name: "risk requires all current facts", data: observationsFor("risk", "RUNNING", 95, true, true), want: true},
		{name: "stable high memory is not risk by itself", data: observationsFor("stable", "RUNNING", 95, true, false), want: false},
		{name: "low node usage is not risk", data: observationsFor("low-node", "RUNNING", 59, true, true), want: false},
		{name: "forecast condition is required", data: observationsFor("no-forecast", "RUNNING", 95, false, true), want: false},
		{name: "ended job is not risk", data: observationsFor("ended", "COMPLETED", 95, true, true), want: false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			result, err := NewRuleEngine().Evaluate(context.Background(), RuleEvaluationRequest{Rule: rule, Observations: test.data, Now: now})
			if err != nil {
				t.Fatal(err)
			}
			got := len(result.Matches) == 1
			if got != test.want {
				t.Fatalf("OOM rule match=%t, want %t: %v", got, test.want, result)
			}
		})
	}
}

func TestRuleEngineOOMMultiNodeObservationsRemainOneJobObject(t *testing.T) {
	now := time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)
	identity := ObjectIdentity{Key: StableObjectKey("cluster=25/job=123456"), Fields: models.JSONB{"cluster_id": uint(25), "job_id": "123456", "user": "alice"}}
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "oom-risk", Name: "OOM risk", ExtensionKey: "slurm-oom-risk", ObjectType: "slurm_job", Enabled: true,
		Conditions: []RuleCondition{
			{MetricKey: "job_state", Operator: "==", Value: "RUNNING"},
			{MetricKey: "node_memory_usage_percent", Operator: ">", Value: 60.0},
			{MetricKey: "oom_node_forecast_exceeds_available", Operator: "==", Value: true},
			{MetricKey: "oom_job_memory_growth_positive", Operator: "==", Value: true},
		},
	}
	observations := make([]Observation, 0, 8)
	for _, node := range []string{"cnode01", "cnode02"} {
		for metricKey, value := range map[string]any{
			"job_state":                           "RUNNING",
			"node_memory_usage_percent":           95.0,
			"oom_node_forecast_exceeds_available": true,
			"oom_job_memory_growth_positive":      true,
		} {
			observations = append(observations, Observation{
				ObjectType: "slurm_job", ObjectIdentity: identity, MetricKey: metricKey, Value: value,
				Dimensions: models.JSONB{"node": node}, SourceTimestamp: now, ObservedAt: now,
				DataQuality: DataQuality{Status: DataQualityOK},
			})
		}
	}
	result, err := NewRuleEngine().Evaluate(context.Background(), RuleEvaluationRequest{Rule: rule, Observations: observations, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Matches) != 1 || len(result.Matches[0].Observations) != len(observations) {
		t.Fatalf("multi-node OOM observations were split or lost: %#v", result.Matches)
	}
}

func TestRuleEngineKeepsNonAdjacentObjectsSeparate(t *testing.T) {
	now := time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)
	observation := func(key string, minute int) Observation {
		return Observation{
			ObjectType: "job", ObjectIdentity: ObjectIdentity{Key: key}, MetricKey: "risk", Value: true,
			SourceTimestamp: now.Add(time.Duration(minute) * time.Minute), ObservedAt: now,
			DataQuality: DataQuality{Status: DataQualityOK},
		}
	}
	result, err := NewRuleEngine().Evaluate(context.Background(), RuleEvaluationRequest{
		Rule: RuleDefinition{
			ContractVersion: ContractVersion, Key: "risk", Name: "Risk", ExtensionKey: "test", ObjectType: "job", Enabled: true,
			Condition: RuleCondition{MetricKey: "risk", Operator: "==", Value: true},
		},
		Observations: []Observation{observation("a", 0), observation("b", 1), observation("a", 2)},
		Now:          now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Matches) != 2 || len(result.Matches[0].Observations) != 2 || len(result.Matches[1].Observations) != 1 {
		t.Fatalf("non-adjacent object grouping is wrong: %#v", result.Matches)
	}
}

func TestRuleDefinitionRejectsUnsupportedComplexConditionShape(t *testing.T) {
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "test", Name: "Test", ExtensionKey: "test", ObjectType: "job",
		Condition: RuleCondition{MetricKey: "memory", Operator: "between", Value: []any{1, 2}},
	}
	if err := rule.Validate(); err == nil {
		t.Fatal("expected v1 rule validation to reject unsupported DSL operator/value")
	}
}
