package extensions

import (
	"fmt"
	"strings"
)

// ExecutionMode controls which side effects an extension evaluation may own.
// It is a task-level binding concern, not an extension identity. The default
// is deliberately legacy so an upgrade cannot implicitly take over state or
// notification delivery.
type ExecutionMode string

const (
	ExecutionModeLegacy ExecutionMode = "legacy"
	ExecutionModeShadow ExecutionMode = "shadow"
	ExecutionModeActive ExecutionMode = "active"
)

func (mode ExecutionMode) String() string {
	return string(mode)
}

// ParseExecutionMode normalizes the persisted task value. An omitted value is
// the backwards-compatible legacy mode; unknown values fail closed instead of
// silently selecting a side-effecting mode.
func ParseExecutionMode(raw string) (ExecutionMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(ExecutionModeLegacy):
		return ExecutionModeLegacy, nil
	case string(ExecutionModeShadow):
		return ExecutionModeShadow, nil
	case string(ExecutionModeActive):
		return ExecutionModeActive, nil
	default:
		return "", fmt.Errorf("unsupported extension execution_mode %q (want legacy, shadow, or active)", raw)
	}
}
