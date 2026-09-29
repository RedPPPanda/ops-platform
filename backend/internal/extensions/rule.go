package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

// RuleDefinition is the platform-level rule shape. The schema has room for
// lifecycle and notification metadata, but the v1 evaluator intentionally
// executes only a flat list of metric comparisons with implicit AND semantics.
// This is the smallest combination needed to express the current OOM business
// conditions; it does not introduce all/any/not, metric-to-metric relations,
// aggregation expressions, or a general DSL.
type RuleDefinition struct {
	ContractVersion string           `json:"contract_version"`
	Key             string           `json:"key"`
	Name            string           `json:"name"`
	ExtensionKey    string           `json:"extension_key"`
	ObjectType      string           `json:"object_type"`
	Enabled         bool             `json:"enabled"`
	Scope           models.JSONB     `json:"scope,omitempty"`
	IntervalSeconds int              `json:"interval_seconds,omitempty"`
	Condition       RuleCondition    `json:"condition,omitempty"`
	Conditions      []RuleCondition  `json:"conditions,omitempty"`
	Recovery        *RuleCondition   `json:"recovery,omitempty"`
	ForSeconds      int              `json:"for_seconds,omitempty"`
	CooldownSeconds int              `json:"cooldown_seconds,omitempty"`
	DedupBy         []string         `json:"dedup_by,omitempty"`
	MaxAgeSeconds   int              `json:"max_age_seconds,omitempty"`
	Notification    RuleNotification `json:"notification,omitempty"`
}

type RuleCondition struct {
	MetricKey string `json:"metric_key"`
	Operator  string `json:"operator"`
	Value     any    `json:"value"`
}

type RuleNotification struct {
	ChannelKey  string `json:"channel_key,omitempty"`
	TemplateKey string `json:"template_key,omitempty"`
}

func (rule RuleDefinition) Validate() error {
	if strings.TrimSpace(rule.ContractVersion) != ContractVersion {
		return fmt.Errorf("unsupported rule contract_version: %s", rule.ContractVersion)
	}
	if strings.TrimSpace(rule.Key) == "" || strings.TrimSpace(rule.Name) == "" {
		return fmt.Errorf("rule key and name are required")
	}
	if strings.TrimSpace(rule.ExtensionKey) == "" {
		return fmt.Errorf("rule extension_key is required")
	}
	if strings.TrimSpace(rule.ObjectType) == "" {
		return fmt.Errorf("rule object_type is required")
	}
	conditions := rule.EvaluationConditions()
	if len(conditions) == 0 {
		return fmt.Errorf("rule requires at least one condition")
	}
	for index, condition := range conditions {
		if err := condition.Validate(); err != nil {
			return fmt.Errorf("rule condition %d: %w", index, err)
		}
	}
	if rule.Recovery != nil {
		if err := rule.Recovery.Validate(); err != nil {
			return fmt.Errorf("rule recovery: %w", err)
		}
		if len(conditions) == 1 && rule.Recovery.MetricKey != conditions[0].MetricKey {
			return fmt.Errorf("rule recovery must use the same metric_key as condition in v1")
		}
	}
	if rule.IntervalSeconds < 0 || rule.ForSeconds < 0 || rule.CooldownSeconds < 0 || rule.MaxAgeSeconds < 0 {
		return fmt.Errorf("rule timing values cannot be negative")
	}
	if err := validateDescriptorNames("dedup field", rule.DedupBy); err != nil {
		return err
	}
	return nil
}

// EvaluationConditions returns the v1 flat condition list. Condition remains
// supported so existing GPFS definitions and serialized configurations keep
// their original shape; Conditions is used when a rule needs more than one
// independently observable business condition, as OOM does.
func (rule RuleDefinition) EvaluationConditions() []RuleCondition {
	if len(rule.Conditions) > 0 {
		return append([]RuleCondition(nil), rule.Conditions...)
	}
	if strings.TrimSpace(rule.Condition.MetricKey) == "" {
		return nil
	}
	return []RuleCondition{rule.Condition}
}

func (condition RuleCondition) Validate() error {
	if strings.TrimSpace(condition.MetricKey) == "" {
		return fmt.Errorf("metric_key is required")
	}
	switch strings.TrimSpace(condition.Operator) {
	case "<", "<=", "==", "!=", ">=", ">":
	default:
		return fmt.Errorf("unsupported operator %q", condition.Operator)
	}
	if err := validateRuleValue(condition.Value); err != nil {
		return err
	}
	return nil
}

func validateRuleValue(value any) error {
	if value == nil {
		return fmt.Errorf("value is required")
	}
	switch typed := value.(type) {
	case string, bool:
		return nil
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return fmt.Errorf("value number must be finite")
		}
	case float32:
		if math.IsNaN(float64(typed)) || math.IsInf(float64(typed), 0) {
			return fmt.Errorf("value number must be finite")
		}
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return fmt.Errorf("value number must be finite")
		}
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return nil
	default:
		return fmt.Errorf("value must be a scalar, got %T", value)
	}
	return nil
}

type RuleEvaluationRequest struct {
	Rule         RuleDefinition
	Observations []Observation
	Now          time.Time
}

func (request RuleEvaluationRequest) Validate() error {
	if err := request.Rule.Validate(); err != nil {
		return err
	}
	if request.Now.IsZero() {
		return fmt.Errorf("rule evaluation now is required")
	}
	return nil
}

type RuleMatch struct {
	RuleKey         string         `json:"rule_key"`
	ObjectType      string         `json:"object_type"`
	ObjectIdentity  ObjectIdentity `json:"object_identity"`
	Observations    []Observation  `json:"observations"`
	SourceTimestamp time.Time      `json:"source_timestamp"`
	ObservedAt      time.Time      `json:"observed_at"`
}

type RuleEvaluationResult struct {
	Matches []RuleMatch  `json:"matches,omitempty"`
	Stats   models.JSONB `json:"stats,omitempty"`
}

func (result RuleEvaluationResult) Validate() error {
	for _, match := range result.Matches {
		if strings.TrimSpace(match.RuleKey) == "" || strings.TrimSpace(match.ObjectType) == "" {
			return fmt.Errorf("rule match identity is incomplete")
		}
		if err := match.ObjectIdentity.Validate(); err != nil {
			return err
		}
		if len(match.Observations) == 0 {
			return fmt.Errorf("rule match must contain observations")
		}
		if match.SourceTimestamp.IsZero() || match.ObservedAt.IsZero() {
			return fmt.Errorf("rule match timestamps are required")
		}
		for _, observation := range match.Observations {
			if err := observation.Validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

// RuleEngine evaluates the condition portion only. A State Engine must later
// interpret ForSeconds, Recovery, CooldownSeconds and deduplication; keeping
// those concerns out of this evaluator prevents the first implementation from
// silently inventing temporal semantics.
type RuleEngine struct{}

func NewRuleEngine() *RuleEngine { return &RuleEngine{} }

func (engine *RuleEngine) Evaluate(ctx context.Context, request RuleEvaluationRequest) (RuleEvaluationResult, error) {
	if engine == nil {
		return RuleEvaluationResult{}, fmt.Errorf("rule engine is required")
	}
	if err := request.Validate(); err != nil {
		return RuleEvaluationResult{}, err
	}
	result := RuleEvaluationResult{Stats: models.JSONB{
		"observations": len(request.Observations), "matched": 0, "stale": 0, "quality_skipped": 0,
	}}
	if !request.Rule.Enabled {
		result.Stats["disabled"] = true
		return result, nil
	}
	maxAge := time.Duration(request.Rule.MaxAgeSeconds) * time.Second
	conditions := request.Rule.EvaluationConditions()
	type objectEvaluation struct {
		identity     ObjectIdentity
		observations []Observation
		satisfied    map[int]struct{}
		sourceAt     time.Time
		observedAt   time.Time
	}
	byObject := map[string]*objectEvaluation{}
	for _, observation := range request.Observations {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if observation.ObjectType != request.Rule.ObjectType {
			continue
		}
		for index, condition := range conditions {
			if observation.MetricKey != condition.MetricKey {
				continue
			}
			if observation.DataQuality.Status != DataQualityOK {
				result.Stats["quality_skipped"] = result.Stats["quality_skipped"].(int) + 1
				continue
			}
			if maxAge > 0 && request.Now.Sub(observation.SourceTimestamp) > maxAge {
				result.Stats["stale"] = result.Stats["stale"].(int) + 1
				continue
			}
			matches, err := compareRuleValues(observation.Value, condition.Value, condition.Operator)
			if err != nil {
				return result, fmt.Errorf("rule %s cannot compare metric %s: %w", request.Rule.Key, condition.MetricKey, err)
			}
			if !matches {
				continue
			}
			key := observation.ObjectIdentity.Key
			object := byObject[key]
			if object == nil {
				object = &objectEvaluation{
					identity:   observation.ObjectIdentity,
					satisfied:  map[int]struct{}{},
					sourceAt:   observation.SourceTimestamp,
					observedAt: observation.ObservedAt,
				}
				byObject[key] = object
			}
			object.satisfied[index] = struct{}{}
			object.observations = append(object.observations, observation)
			if observation.SourceTimestamp.After(object.sourceAt) {
				object.sourceAt = observation.SourceTimestamp
			}
			if observation.ObservedAt.After(object.observedAt) {
				object.observedAt = observation.ObservedAt
			}
		}
	}
	keys := make([]string, 0, len(byObject))
	for key := range byObject {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		object := byObject[key]
		if len(object.satisfied) != len(conditions) {
			continue
		}
		result.Matches = append(result.Matches, RuleMatch{
			RuleKey: request.Rule.Key, ObjectType: request.Rule.ObjectType,
			ObjectIdentity: object.identity, Observations: object.observations,
			SourceTimestamp: object.sourceAt, ObservedAt: object.observedAt,
		})
	}
	result.Stats["matched"] = len(result.Matches)
	if err := result.Validate(); err != nil {
		return RuleEvaluationResult{}, err
	}
	return result, nil
}

func compareRuleValues(left, right any, operator string) (bool, error) {
	leftNumber, leftOK := ruleNumber(left)
	rightNumber, rightOK := ruleNumber(right)
	if leftOK && rightOK {
		switch operator {
		case "<":
			return leftNumber < rightNumber, nil
		case "<=":
			return leftNumber <= rightNumber, nil
		case "==":
			return leftNumber == rightNumber, nil
		case "!=":
			return leftNumber != rightNumber, nil
		case ">=":
			return leftNumber >= rightNumber, nil
		case ">":
			return leftNumber > rightNumber, nil
		}
	}
	if operator != "==" && operator != "!=" {
		return false, fmt.Errorf("operator %s requires numeric values", operator)
	}
	var equal bool
	switch typedLeft := left.(type) {
	case string:
		typedRight, ok := right.(string)
		if !ok {
			return false, fmt.Errorf("condition and observation value types differ")
		}
		equal = typedLeft == typedRight
	case bool:
		typedRight, ok := right.(bool)
		if !ok {
			return false, fmt.Errorf("condition and observation value types differ")
		}
		equal = typedLeft == typedRight
	default:
		return false, fmt.Errorf("unsupported non-numeric value type %T", left)
	}
	if operator == "!=" {
		return !equal, nil
	}
	return equal, nil
}

func ruleNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
	case float32:
		parsed := float64(typed)
		return parsed, !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
	case float64:
		return typed, !math.IsNaN(typed) && !math.IsInf(typed, 0)
	case int:
		return float64(typed), true
	case int8:
		return float64(typed), true
	case int16:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint8:
		return float64(typed), true
	case uint16:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	default:
		return 0, false
	}
}
