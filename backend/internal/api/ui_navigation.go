package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ops-platform/backend/internal/config"

	"github.com/gin-gonic/gin"
)

type UINavConfig struct {
	Portal   string          `json:"portal"`
	Version  int             `json:"version"`
	Features map[string]bool `json:"features"`
	Items    []UINavItem     `json:"items"`
}

const UIFeatureMonitoringLoginNodeGovernance = "monitoring.login_node_governance"

var defaultUIFeatures = map[string]bool{
	UIFeatureMonitoringLoginNodeGovernance: false,
}

type UINavItem struct {
	Key          string      `json:"key"`
	Title        string      `json:"title"`
	Path         string      `json:"path,omitempty"`
	Icon         string      `json:"icon,omitempty"`
	ComponentKey string      `json:"component_key,omitempty"`
	Permissions  []string    `json:"permissions,omitempty"`
	Order        int         `json:"order,omitempty"`
	Enabled      bool        `json:"enabled"`
	Children     []UINavItem `json:"children,omitempty"`
}

func GetUINavigation(c *gin.Context) {
	portal := strings.TrimSpace(c.DefaultQuery("portal", "admin"))
	if portal == "" {
		portal = "admin"
	}
	if portal != "admin" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported portal"})
		return
	}

	nav, err := loadUINavigation(portal)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	nav.Items = filterUINavigationItems(c, nav.Items)
	c.JSON(http.StatusOK, nav)
}

func loadUINavigation(portal string) (UINavConfig, error) {
	dir, err := config.ResolveConfigDir("ui-navigation")
	if err != nil {
		return UINavConfig{}, err
	}
	path := filepath.Join(dir, portal+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return UINavConfig{}, fmt.Errorf("load ui navigation failed: %w", err)
	}
	var nav UINavConfig
	if err := json.Unmarshal(raw, &nav); err != nil {
		return UINavConfig{}, fmt.Errorf("parse ui navigation failed: %w", err)
	}
	nav.Features = normalizeUIFeatures(nav.Features)
	nav.Items = normalizeUINavigationItems(nav.Items)
	return nav, nil
}

func normalizeUIFeatures(features map[string]bool) map[string]bool {
	result := make(map[string]bool, len(defaultUIFeatures)+len(features))
	for key, value := range defaultUIFeatures {
		result[key] = value
	}
	for key, value := range features {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		result[key] = value
	}
	return result
}

func normalizeUINavigationItems(items []UINavItem) []UINavItem {
	result := make([]UINavItem, 0, len(items))
	for _, item := range items {
		item.Key = strings.TrimSpace(item.Key)
		item.Title = strings.TrimSpace(item.Title)
		item.Path = strings.TrimSpace(item.Path)
		item.Icon = strings.TrimSpace(item.Icon)
		item.ComponentKey = strings.TrimSpace(item.ComponentKey)
		if item.Key == "" || item.Title == "" || !item.Enabled {
			continue
		}
		item.Permissions = normalizedTextList(item.Permissions)
		item.Children = normalizeUINavigationItems(item.Children)
		result = append(result, item)
	}
	sort.SliceStable(result, func(left, right int) bool {
		if result[left].Order == result[right].Order {
			return result[left].Key < result[right].Key
		}
		return result[left].Order < result[right].Order
	})
	return result
}

func filterUINavigationItems(c *gin.Context, items []UINavItem) []UINavItem {
	result := make([]UINavItem, 0, len(items))
	for _, item := range items {
		item.Children = filterUINavigationItems(c, item.Children)
		if len(item.Permissions) > 0 && !requestHasAnyPermission(c, item.Permissions) {
			if len(item.Children) == 0 {
				continue
			}
			item.Path = ""
			item.ComponentKey = ""
		}
		if item.Path == "" && len(item.Children) == 0 {
			continue
		}
		result = append(result, item)
	}
	return result
}

func requestHasAnyPermission(c *gin.Context, permissions []string) bool {
	for _, permission := range permissions {
		if requestHasPermission(c, permission) {
			return true
		}
	}
	return false
}

func normalizedTextList(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
