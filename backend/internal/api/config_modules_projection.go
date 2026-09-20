package api

import (
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func recordConfigProjectionSync(key string, err error) {
	configProjectionStatusMu.Lock()
	entry := configProjectionStatusEntries[key]
	if entry.Key == "" {
		entry.Key = key
		entry.Title = key
	}
	if projector, ok := configProjectionRegistry[key]; ok {
		entry.Title = projector.Title
		entry.Directory = projector.Directory
	}
	now := time.Now()
	entry.LastAttemptAt = &now
	if err != nil {
		entry.LastError = err.Error()
	} else {
		entry.LastSuccessAt = &now
		entry.LastError = ""
	}
	configProjectionStatusEntries[key] = entry
	configProjectionStatusMu.Unlock()

	persistConfigProjectionSync(entry, err, now)
}

func persistConfigProjectionSync(entry configProjectionStatusEntry, syncErr error, now time.Time) {
	if database.DB == nil || entry.Key == "" {
		return
	}
	status := "ok"
	errorMessage := ""
	if syncErr != nil {
		status = "error"
		errorMessage = syncErr.Error()
	}
	items := configProjectionItemCount(entry.Key)
	var state models.ConfigProjectionState
	result := database.DB.Where("key = ?", entry.Key).First(&state)
	stateFound := result.Error == nil
	previousStatus := state.Status
	previousItems := state.Items
	if result.Error != nil {
		state = models.ConfigProjectionState{
			Key:       entry.Key,
			Title:     entry.Title,
			Directory: entry.Directory,
			CreatedAt: now,
		}
	}
	unchangedSuccess := stateFound && syncErr == nil && previousStatus == status && previousItems == items && state.Title == entry.Title && state.Directory == entry.Directory
	if unchangedSuccess && state.LastAttemptAt != nil && now.Sub(*state.LastAttemptAt) < 5*time.Minute {
		return
	}
	state.Title = entry.Title
	state.Directory = entry.Directory
	state.Status = status
	state.Items = items
	state.LastAttemptAt = &now
	state.LastError = errorMessage
	state.SyncCount++
	if syncErr != nil {
		state.FailCount++
	} else {
		state.LastSuccessAt = &now
	}
	state.UpdatedAt = now
	_ = database.DB.Save(&state).Error

	// The state row is the current heartbeat. The event table is an audit log,
	// so recording every successful implicit projection (including ordinary
	// page reads) only creates millions of identical rows and large indexes.
	// Keep events for the first result, a material change, or an error.
	if stateFound && syncErr == nil && previousStatus == status && previousItems == items {
		return
	}
	event := models.ConfigProjectionSyncEvent{
		Key:       entry.Key,
		Title:     entry.Title,
		Directory: entry.Directory,
		Status:    status,
		Items:     items,
		Error:     errorMessage,
		CreatedAt: now,
	}
	_ = database.DB.Create(&event).Error
}

func configProjectionStatuses() []ConfigProjectionStatus {
	result := make([]ConfigProjectionStatus, 0, len(configProjectionVisibleOrder))
	for _, key := range configProjectionVisibleOrder {
		result = append(result, configProjectionStatusForKey(key))
	}
	return result
}

func configProjectionStatusForKey(key string) ConfigProjectionStatus {
	configProjectionStatusMu.Lock()
	entry := configProjectionStatusEntries[key]
	configProjectionStatusMu.Unlock()
	if projector, ok := configProjectionRegistry[key]; ok {
		entry.Key = firstNonEmpty(entry.Key, projector.Key)
		entry.Title = firstNonEmpty(entry.Title, projector.Title)
		entry.Directory = firstNonEmpty(entry.Directory, projector.Directory)
	}
	if database.DB != nil {
		var state models.ConfigProjectionState
		if err := database.DB.Where("key = ?", key).First(&state).Error; err == nil {
			return ConfigProjectionStatus{
				Key:           state.Key,
				Title:         firstNonEmpty(state.Title, entry.Title),
				Directory:     firstNonEmpty(state.Directory, entry.Directory),
				Status:        firstNonEmpty(state.Status, "never_synced"),
				LastAttemptAt: state.LastAttemptAt,
				LastSuccessAt: state.LastSuccessAt,
				LastError:     state.LastError,
				Items:         configProjectionItemCount(key),
				SyncCount:     state.SyncCount,
				FailCount:     state.FailCount,
			}
		}
	}
	status := "never_synced"
	if entry.LastAttemptAt != nil {
		status = "ok"
	}
	if strings.TrimSpace(entry.LastError) != "" {
		status = "error"
	}
	return ConfigProjectionStatus{
		Key:           entry.Key,
		Title:         entry.Title,
		Directory:     entry.Directory,
		Status:        status,
		LastAttemptAt: entry.LastAttemptAt,
		LastSuccessAt: entry.LastSuccessAt,
		LastError:     entry.LastError,
		Items:         configProjectionItemCount(key),
	}
}

func forceSyncConfigProjectionScope(scope string) error {
	scope = strings.TrimSpace(scope)
	if scope == "all" {
		for _, key := range configProjectionSyncAllOrder {
			projector, ok := configProjectionRegistry[key]
			if !ok || projector.Sync == nil {
				continue
			}
			if err := projector.Sync(true); err != nil {
				return err
			}
		}
		return nil
	}
	projector, ok := configProjectionRegistry[scope]
	if !ok || projector.Sync == nil {
		return errInvalidQuery("unsupported config projection scope")
	}
	scopeProjector, ok := configProjectionRegistry[projector.SyncScope]
	if ok && scopeProjector.Sync != nil {
		return scopeProjector.Sync(true)
	}
	return projector.Sync(true)
}

func configProjectionItemCount(key string) int64 {
	projector, ok := configProjectionRegistry[key]
	if !ok || projector.Count == nil {
		return 0
	}
	return projector.Count()
}

func countConfigProjectionItems(model any, query any, args ...any) int64 {
	if database.DB == nil {
		return 0
	}
	var count int64
	_ = database.DB.Model(model).Where(query, args...).Count(&count).Error
	return count
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
