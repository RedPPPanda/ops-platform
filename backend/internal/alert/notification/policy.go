// Package notification contains alert-notification business rules that do not
// depend on HTTP, persistence, or delivery transports.
package notification

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

// Aggregation describes when matching events are grouped into a digest.
type Aggregation struct {
	Enabled      bool
	DelaySeconds int
	GroupBy      []string
	RuleKeys     map[string]struct{}
}

// IdentifierAllowed matches either a config definition key or its public key.
// An empty allow-list means no filtering.
func IdentifierAllowed(definitionKey string, key string, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	if _, ok := allowed[definitionKey]; ok {
		return true
	}
	_, ok := allowed[key]
	return ok
}

// PolicyMatches reports whether an event satisfies every configured policy
// selector. Missing and empty selectors behave as wildcards for compatibility.
func PolicyMatches(policy models.AlertNotificationPolicy, event models.AlertEvent) bool {
	match := nonNilJSONB(policy.Match)
	return matchStringList(match, "severity", event.Severity) &&
		matchStringList(match, "status", event.Status) &&
		matchStringList(match, "rule_key", event.AlertRule.Key, event.AlertRule.DefinitionKey, event.MetricKey) &&
		matchStringList(match, "cluster_code", event.Cluster.Code) &&
		matchStringList(match, "hostname", event.Hostname)
}

// ActionAllowed reports whether a route handles the current event status.
// Routes without an explicit action list retain the historical firing-only
// behavior.
func ActionAllowed(channelKey string, actions map[string]struct{}, status string) bool {
	if strings.TrimSpace(channelKey) == "" {
		return false
	}
	if len(actions) == 0 {
		return status == "firing"
	}
	_, ok := actions[status]
	return ok
}

// ParseAggregation normalizes the configuration defaults used by dispatch.
func ParseAggregation(config models.JSONB) Aggregation {
	config = nonNilJSONB(config)
	if !boolValue(config["enabled"]) {
		return Aggregation{}
	}
	delay := intValue(config["delay_seconds"], 300)
	if delay <= 0 {
		delay = 300
	}
	groupBy := stringList(config["group_by"])
	if len(groupBy) == 0 {
		groupBy = []string{"cluster", "user", "rule_key"}
	}
	return Aggregation{
		Enabled:      true,
		DelaySeconds: delay,
		GroupBy:      groupBy,
		RuleKeys:     stringSet(config["rule_keys"]),
	}
}

// AggregationApplies limits digest aggregation to configured rule identities.
func AggregationApplies(config Aggregation, event models.AlertEvent) bool {
	if !config.Enabled {
		return false
	}
	if len(config.RuleKeys) == 0 {
		return true
	}
	for _, key := range []string{event.AlertRule.Key, event.AlertRule.DefinitionKey, event.MetricKey} {
		if _, ok := config.RuleKeys[strings.TrimSpace(key)]; ok {
			return true
		}
	}
	return false
}

// DigestReady applies the configured delay from the earliest known event time.
func DigestReady(event models.AlertEvent, config Aggregation, now time.Time) bool {
	start := event.FirstFiredAt
	if start.IsZero() {
		start = event.CreatedAt
	}
	if start.IsZero() {
		start = now
	}
	return now.Sub(start) >= time.Duration(config.DelaySeconds)*time.Second
}

func matchStringList(config models.JSONB, key string, values ...string) bool {
	raw, ok := config[key]
	if !ok || raw == nil {
		return true
	}
	allowed := stringSet(raw)
	if len(allowed) == 0 {
		return true
	}
	for _, value := range values {
		if _, ok := allowed[strings.TrimSpace(value)]; ok {
			return true
		}
	}
	return false
}

func nonNilJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return models.JSONB{}
	}
	return value
}

func boolValue(raw any) bool {
	switch typed := raw.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "1", "true", "yes", "y", "on", "enabled":
			return true
		}
	case float64:
		return typed != 0
	case int:
		return typed != 0
	}
	return false
}

func intValue(raw any, fallback int) int {
	switch typed := raw.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		value, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return value
		}
	}
	return fallback
}

func stringList(raw any) []string {
	var values []string
	switch typed := raw.(type) {
	case []any:
		values = make([]string, 0, len(typed))
		for _, item := range typed {
			values = append(values, fmt.Sprint(item))
		}
	case []string:
		values = typed
	case string:
		values = strings.Split(typed, ",")
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, value)
		}
	}
	return result
}

func stringSet(raw any) map[string]struct{} {
	result := map[string]struct{}{}
	for _, value := range stringList(raw) {
		result[value] = struct{}{}
	}
	return result
}
