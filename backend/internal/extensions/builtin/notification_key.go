package builtin

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/extensions"
)

// retryAwareDedupKey keeps a notification attempt idempotent across retries.
// A pending key is authoritative because NotificationSequence is incremented
// when a claim is acquired and therefore is not itself the notification
// identity. The dedup_key observation fallback preserves retry identity for
// states created before the pending-key field was introduced.
func retryAwareDedupKey(state extensions.StateRecord, freshKey string) string {
	if pending := extensions.PendingNotificationKey(state); pending != "" {
		return pending
	}
	if state.NextRetryAt != nil {
		previous := strings.TrimSpace(fmt.Sprint(state.Data["dedup_key"]))
		if previous != "" && previous != "<nil>" {
			return previous
		}
	}
	return freshKey
}
