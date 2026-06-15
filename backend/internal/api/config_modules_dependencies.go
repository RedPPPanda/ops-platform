package api

type ConfigModuleDependencyStatus struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Items     int64  `json:"items"`
	LastError string `json:"last_error,omitempty"`
	Blocking  bool   `json:"blocking"`
}

func ConfigModuleDependencyStatuses(keys []string) []ConfigModuleDependencyStatus {
	result := make([]ConfigModuleDependencyStatus, 0, len(keys))
	seen := map[string]struct{}{}
	for _, key := range keys {
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		status := configProjectionStatusForKey(key)
		result = append(result, ConfigModuleDependencyStatus{
			Key:       status.Key,
			Title:     status.Title,
			Status:    status.Status,
			Items:     status.Items,
			LastError: status.LastError,
			Blocking:  status.Status == "error",
		})
	}
	return result
}
