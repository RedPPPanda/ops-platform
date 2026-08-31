package jobs

import (
	"context"
	"fmt"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/models"
)

var runMonitorDefinitionCurrentJobDualRead = api.RunMonitorDefinitionCurrentJobDualRead

func runMonitorDefinitionDualRead(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policy := taskSection(config, "policy")
	if !taskSectionBool(policy, "enabled", true) {
		return taskRunResult{Message: "monitor definition dual read disabled"}, nil
	}
	definitionID := uint(taskSectionInt(taskSection(config, "query"), "monitor_definition_id", 0))
	result, err := runMonitorDefinitionCurrentJobDualRead(ctx, definitionID, "scheduler")
	if err != nil {
		return taskRunResult{}, err
	}
	message := fmt.Sprintf("definition=%d gate=%v matched=%v mismatched=%v missing=%v missing_definition=%v sticky_nodes=%v legacy_node_writers=%v", definitionID, result["gate_status"], result["matched"], result["mismatched"], result["missing_in_platform"], result["missing_in_definition"], result["legacy_sticky_node_values"], result["active_legacy_node_writers"])
	switch fmt.Sprint(result["gate_status"]) {
	case "failed":
		return taskRunResult{Message: message}, fmt.Errorf("dual-read business gate failed: %s", message)
	case "degraded":
		return taskRunResult{Message: message, Status: "degraded"}, nil
	default:
		return taskRunResult{Message: message}, nil
	}
}
