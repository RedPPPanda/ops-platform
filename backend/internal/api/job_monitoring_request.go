package api

import (
	"fmt"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func parseJobMonitoringRequest(c *gin.Context, config jobMetricConfig) (jobMonitoringRequest, error) {
	req := jobMonitoringRequest{
		JobID:     strings.TrimSpace(c.Query("job_id")),
		User:      strings.TrimSpace(c.Query("user")),
		Node:      strings.TrimSpace(c.Query("node")),
		State:     strings.TrimSpace(c.Query("state")),
		SortBy:    strings.TrimSpace(c.Query("sort")),
		SortOrder: strings.ToLower(strings.TrimSpace(c.Query("sort_order"))),
		Page:      queryInt(c, "page", 1),
		PageSize:  queryInt(c, "page_size", queryInt(c, "limit", 50)),
	}
	if err := validateJobMonitoringFilterValue("job_id", req.JobID); err != nil {
		return req, err
	}
	if err := validateJobMonitoringFilterValue("user", req.User); err != nil {
		return req, err
	}
	if err := validateJobMonitoringFilterValue("node", req.Node); err != nil {
		return req, err
	}
	if err := validateJobMonitoringStateFilter(req.State, config); err != nil {
		return req, err
	}
	if req.SortBy == "" {
		req.SortBy = configuredJobMonitoringDefaultSort(config)
	}
	if !jobMonitoringAllowedSorts(config)[req.SortBy] {
		return req, fmt.Errorf("unsupported job monitoring sort: %s", req.SortBy)
	}
	if req.SortOrder != "asc" {
		req.SortOrder = "desc"
	}
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 50
	}
	if req.PageSize > 500 {
		req.PageSize = 500
	}
	return req, nil
}

func validateJobMonitoringStateFilter(value string, config jobMetricConfig) error {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return nil
	}
	if jobMonitoringAttentionFilterKey(config) == strings.ToLower(value) {
		return nil
	}
	if _, ok := jobMonitoringStateFilterGroups()[value]; ok {
		return nil
	}
	if len(config.ValidJobStates) == 0 {
		return validateJobMonitoringFilterValue("state", value)
	}
	if _, ok := config.ValidJobStates[value]; !ok {
		return fmt.Errorf("unsupported job monitoring state: %s", value)
	}
	return nil
}

func jobMonitoringStateFilterGroups() map[string]map[string]struct{} {
	return map[string]map[string]struct{}{
		"RUNNING": {
			"RUNNING": {},
		},
		"PENDING": {
			"PENDING": {},
		},
		"CONFIGURING": {
			"CONFIGURING": {},
			"RESIZING":    {},
			"SIGNALING":   {},
			"STAGE_OUT":   {},
		},
		"COMPLETING": {
			"COMPLETING": {},
		},
		"SUSPENDED": {
			"SUSPENDED": {},
			"STOPPED":   {},
		},
		"FAILED": {
			"BOOT_FAIL":     {},
			"CANCELLED":     {},
			"DEADLINE":      {},
			"FAILED":        {},
			"NODE_FAIL":     {},
			"OUT_OF_MEMORY": {},
			"PREEMPTED":     {},
			"REVOKED":       {},
			"SPECIAL_EXIT":  {},
			"TIMEOUT":       {},
		},
	}
}

func jobMonitoringStateFilterMatches(state string, filter string) bool {
	filter = strings.ToUpper(strings.TrimSpace(filter))
	if filter == "" {
		return true
	}
	state = strings.ToUpper(strings.TrimSpace(state))
	if state == "" {
		return false
	}
	if group, ok := jobMonitoringStateFilterGroups()[filter]; ok {
		_, ok := group[state]
		return ok
	}
	return state == filter
}

func jobMonitoringItemFilterMatches(item JobMonitoringItem, filter string, config jobMetricConfig) bool {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter == "" {
		return true
	}
	if filter == jobMonitoringAttentionFilterKey(config) {
		return jobMonitoringAttentionFilterMatches(item, config.View.AttentionFilter)
	}
	return jobMonitoringStateFilterMatches(item.State, filter)
}

func jobMonitoringAttentionFilterKey(config jobMetricConfig) string {
	key := strings.ToLower(strings.TrimSpace(config.View.AttentionFilter.Key))
	if key == "" {
		return "attention"
	}
	return key
}

func jobMonitoringAttentionFilterMatches(item JobMonitoringItem, filter JobMonitoringAttentionFilter) bool {
	if !jobMonitoringAttentionRuntimeEligible(item) {
		return false
	}
	state := strings.ToUpper(strings.TrimSpace(item.State))
	for _, group := range filter.StateGroups {
		if jobMonitoringStateFilterMatches(state, group) {
			return true
		}
	}
	for _, candidate := range filter.States {
		if strings.EqualFold(state, strings.TrimSpace(candidate)) {
			return true
		}
	}
	health := strings.ToLower(strings.TrimSpace(item.Health))
	for _, candidate := range filter.HealthValues {
		if strings.EqualFold(health, strings.TrimSpace(candidate)) {
			return true
		}
	}
	return false
}

func jobMonitoringAttentionRuntimeEligible(item JobMonitoringItem) bool {
	const minRuntimeSeconds = 30 * 60
	if item.ElapsedSeconds != nil {
		return *item.ElapsedSeconds >= minRuntimeSeconds
	}
	if item.StartTime != nil {
		return time.Since(*item.StartTime) >= minRuntimeSeconds*time.Second
	}
	return false
}

func validateJobMonitoringFilterValue(name string, value string) error {
	if len(value) > 128 {
		return fmt.Errorf("%s filter is too long", name)
	}
	for _, char := range value {
		if char < 32 || char == 127 {
			return fmt.Errorf("%s filter contains control characters", name)
		}
	}
	return nil
}

func configuredJobMonitoringDefaultSort(config jobMetricConfig) string {
	for _, item := range config.View.SortOptions {
		if strings.TrimSpace(item.Value) != "" {
			return item.Value
		}
	}
	return ""
}

func jobMonitoringAllowedSorts(config jobMetricConfig) map[string]bool {
	allowed := map[string]bool{}
	for key := range config.Fields {
		allowed[key] = true
	}
	for _, item := range config.View.SortOptions {
		if value := strings.TrimSpace(item.Value); value != "" {
			allowed[value] = true
		}
	}
	for _, item := range config.View.Columns {
		if item.Sortable {
			if value := strings.TrimSpace(item.SortKey); value != "" {
				allowed[value] = true
			}
			if value := strings.TrimSpace(item.Key); value != "" {
				allowed[value] = true
			}
		}
	}
	for _, item := range config.TopConfigs {
		if value := strings.TrimSpace(item.SortBy); value != "" {
			allowed[value] = true
		}
	}
	return allowed
}
