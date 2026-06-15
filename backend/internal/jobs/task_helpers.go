package jobs

import "strings"

func clusterStatusCounts(values map[string]int64) []map[string]any {
	return []map[string]any{
		{"status": "online", "count": values["online"]},
		{"status": "stale", "count": values["stale"]},
		{"status": "offline", "count": values["offline"]},
	}
}

func truncateTaskMessage(value string) string {
	value = strings.TrimSpace(value)
	if len(value) <= 1000 {
		return value
	}
	return value[:1000]
}
