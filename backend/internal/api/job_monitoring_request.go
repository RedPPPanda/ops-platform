package api

import (
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
)

func parseJobMonitoringRequest(c *gin.Context, config jobMetricConfig) (jobMonitoringRequest, error) {
	req := jobMonitoringRequest{
		User:      strings.TrimSpace(c.Query("user")),
		Node:      strings.TrimSpace(c.Query("node")),
		SortBy:    strings.TrimSpace(c.Query("sort")),
		SortOrder: strings.ToLower(strings.TrimSpace(c.Query("sort_order"))),
		Page:      queryInt(c, "page", 1),
		PageSize:  queryInt(c, "page_size", queryInt(c, "limit", 50)),
	}
	if err := validateJobMonitoringFilterValue("user", req.User); err != nil {
		return req, err
	}
	if err := validateJobMonitoringFilterValue("node", req.Node); err != nil {
		return req, err
	}
	if req.SortBy == "" {
		req.SortBy = defaultJobMonitoringSort(config)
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

func defaultJobMonitoringSort(config jobMetricConfig) string {
	for _, item := range config.View.SortOptions {
		if strings.TrimSpace(item.Value) != "" {
			return item.Value
		}
	}
	return "cpu"
}

func jobMonitoringAllowedSorts(config jobMetricConfig) map[string]bool {
	allowed := map[string]bool{
		"cpu":                true,
		"cpu_usage":          true,
		"allocated_cpu":      true,
		"memory":             true,
		"allocated_memory":   true,
		"read":               true,
		"write":              true,
		"io":                 true,
		"processes":          true,
		"allocated_gpu":      true,
		"gpu_memory":         true,
		"gpu_processes":      true,
		"gpu_usage":          true,
		"submit_time":        true,
		"start_time":         true,
		"elapsed_seconds":    true,
		"queue_seconds":      true,
		"time_limit_seconds": true,
		"time_left_seconds":  true,
	}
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
