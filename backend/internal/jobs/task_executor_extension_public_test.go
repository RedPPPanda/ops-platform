package jobs

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestSuppressUnavailableExtensionNotificationsFailsClosed(t *testing.T) {
	config := models.JSONB{
		"policy": models.JSONB{
			"enabled": true,
			"dry_run": true,
		},
	}

	updated, suppressed := suppressUnavailableExtensionNotifications(config, false)
	if !suppressed {
		t.Fatal("notification delivery should be suppressed without a sender")
	}
	policy := taskSection(updated, "policy")
	if taskSectionBool(policy, "notification_enabled", true) {
		t.Fatal("notification_enabled should be forced false without a sender")
	}
	if taskSectionBool(taskSection(config, "policy"), "notification_enabled", false) {
		t.Fatal("source configuration must not be mutated")
	}

	unchanged, suppressed := suppressUnavailableExtensionNotifications(config, true)
	if suppressed {
		t.Fatal("notification delivery should not be marked suppressed when a sender exists")
	}
	if taskSectionBool(taskSection(unchanged, "policy"), "notification_enabled", false) {
		t.Fatal("sender-backed configuration should not be changed")
	}
}
