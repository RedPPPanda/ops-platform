package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const alertNotificationDefinitionSource = "config_file"

var alertNotificationConfigMu sync.Mutex

type alertNotificationChannelConfigItem struct {
	Key         string       `json:"key"`
	Name        string       `json:"name"`
	Type        string       `json:"type"`
	Enabled     bool         `json:"enabled"`
	Config      models.JSONB `json:"config"`
	Description string       `json:"description"`
}

type alertNotificationPolicyConfigItem struct {
	Key                   string       `json:"key"`
	Name                  string       `json:"name"`
	Enabled               bool         `json:"enabled"`
	Match                 models.JSONB `json:"match"`
	Routes                models.JSONB `json:"routes"`
	Priority              int          `json:"priority"`
	RepeatIntervalSeconds int          `json:"repeat_interval_seconds"`
	Description           string       `json:"description"`
}

type alertNotificationChannelConfigPackage struct {
	Items []alertNotificationChannelConfigItem `json:"items"`
}

type alertNotificationPolicyConfigPackage struct {
	Items []alertNotificationPolicyConfigItem `json:"items"`
}

func syncAlertNotificationConfigProjection() error {
	return syncAlertNotificationConfigProjectionWithForce(false)
}

func forceSyncAlertNotificationConfigProjection() error {
	return syncAlertNotificationConfigProjectionWithForce(true)
}

func syncAlertNotificationConfigProjectionWithForce(force bool) error {
	_ = force
	alertNotificationConfigMu.Lock()
	defer alertNotificationConfigMu.Unlock()
	if err := syncAlertNotificationChannelsLocked(); err != nil {
		recordConfigProjectionSync("alert_notification_channels", err)
		recordConfigProjectionSync("alert_notifications", err)
		return err
	}
	recordConfigProjectionSync("alert_notification_channels", nil)
	err := syncAlertNotificationPoliciesLocked()
	recordConfigProjectionSync("alert_notification_policies", err)
	recordConfigProjectionSync("alert_notifications", err)
	return err
}

func syncAlertNotificationChannelsLocked() error {
	items, err := loadAlertNotificationChannelConfigFiles()
	if err != nil {
		return err
	}
	desired := map[string]struct{}{}
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" {
			return fmt.Errorf("alert notification channel key is required")
		}
		desired[item.Key] = struct{}{}
		if err := upsertAlertNotificationChannelConfigProjection(item); err != nil {
			return err
		}
	}
	var current []models.AlertNotificationChannel
	if err := database.DB.Where("definition_source = ?", alertNotificationDefinitionSource).Find(&current).Error; err != nil {
		return err
	}
	for _, item := range current {
		if _, ok := desired[item.DefinitionKey]; ok {
			continue
		}
		if alertNotificationChannelHasDeliveries(item.ID) {
			if err := database.DB.Model(&item).Updates(map[string]any{
				"definition_source": "orphaned_config_file",
				"enabled":           false,
				"config":            models.JSONB{},
				"description":       "disabled because config file was removed but delivery history still references this channel",
			}).Error; err != nil {
				return err
			}
			continue
		}
		if err := database.DB.Delete(&item).Error; err != nil {
			return err
		}
	}
	return nil
}

func alertNotificationChannelHasDeliveries(channelID uint) bool {
	var count int64
	if err := database.DB.Model(&models.AlertNotificationDelivery{}).Where("channel_id = ?", channelID).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func syncAlertNotificationPoliciesLocked() error {
	items, err := loadAlertNotificationPolicyConfigFiles()
	if err != nil {
		return err
	}
	desired := map[string]struct{}{}
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" {
			return fmt.Errorf("alert notification policy key is required")
		}
		desired[item.Key] = struct{}{}
		if err := upsertAlertNotificationPolicyConfigProjection(item); err != nil {
			return err
		}
	}
	var current []models.AlertNotificationPolicy
	if err := database.DB.Where("definition_source = ?", alertNotificationDefinitionSource).Find(&current).Error; err != nil {
		return err
	}
	for _, item := range current {
		if _, ok := desired[item.DefinitionKey]; ok {
			continue
		}
		if err := database.DB.Delete(&item).Error; err != nil {
			return err
		}
	}
	return nil
}

func loadAlertNotificationChannelConfigFiles() ([]alertNotificationChannelConfigItem, error) {
	dir, err := alertNotificationChannelConfigDir()
	if err != nil {
		return nil, err
	}
	return loadConfigItemsFromDir(dir, parseAlertNotificationChannelConfigFile, func(item alertNotificationChannelConfigItem) string {
		return item.Key
	}, func(item alertNotificationChannelConfigItem, defaultKey string) alertNotificationChannelConfigItem {
		item.Key = defaultString(strings.TrimSpace(item.Key), defaultKey)
		return item
	})
}

func loadAlertNotificationPolicyConfigFiles() ([]alertNotificationPolicyConfigItem, error) {
	dir, err := alertNotificationPolicyConfigDir()
	if err != nil {
		return nil, err
	}
	return loadConfigItemsFromDir(dir, parseAlertNotificationPolicyConfigFile, func(item alertNotificationPolicyConfigItem) string {
		return item.Key
	}, func(item alertNotificationPolicyConfigItem, defaultKey string) alertNotificationPolicyConfigItem {
		item.Key = defaultString(strings.TrimSpace(item.Key), defaultKey)
		return item
	})
}

func parseAlertNotificationChannelConfigFile(data []byte) ([]alertNotificationChannelConfigItem, error) {
	var single alertNotificationChannelConfigItem
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Name) != "" {
		return []alertNotificationChannelConfigItem{single}, nil
	}
	var items []alertNotificationChannelConfigItem
	if err := json.Unmarshal(data, &items); err == nil {
		return items, nil
	}
	var payload alertNotificationChannelConfigPackage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func parseAlertNotificationPolicyConfigFile(data []byte) ([]alertNotificationPolicyConfigItem, error) {
	var single alertNotificationPolicyConfigItem
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Name) != "" {
		return []alertNotificationPolicyConfigItem{single}, nil
	}
	var items []alertNotificationPolicyConfigItem
	if err := json.Unmarshal(data, &items); err == nil {
		return items, nil
	}
	var payload alertNotificationPolicyConfigPackage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func upsertAlertNotificationChannelConfigProjection(item alertNotificationChannelConfigItem) error {
	channel := models.AlertNotificationChannel{
		DefinitionSource: alertNotificationDefinitionSource,
		DefinitionKey:    item.Key,
		Key:              item.Key,
		Name:             item.Name,
		Type:             defaultString(strings.TrimSpace(item.Type), "webhook"),
		Enabled:          item.Enabled,
		Config:           ensureJSONB(item.Config),
		Description:      item.Description,
	}
	return database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.AlertNotificationChannel
		err := tx.Where("definition_source = ? AND definition_key = ?", alertNotificationDefinitionSource, item.Key).First(&existing).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if err == nil {
			return tx.Model(&existing).Updates(map[string]any{
				"key":         channel.Key,
				"name":        channel.Name,
				"type":        channel.Type,
				"enabled":     channel.Enabled,
				"config":      channel.Config,
				"description": channel.Description,
			}).Error
		}
		if err := tx.Omit("enabled").Create(&channel).Error; err != nil {
			return err
		}
		return tx.Model(&channel).UpdateColumn("enabled", channel.Enabled).Error
	})
}

func upsertAlertNotificationPolicyConfigProjection(item alertNotificationPolicyConfigItem) error {
	repeat := item.RepeatIntervalSeconds
	if repeat <= 0 {
		repeat = 1800
	}
	priority := item.Priority
	if priority <= 0 {
		priority = 100
	}
	policy := models.AlertNotificationPolicy{
		DefinitionSource:      alertNotificationDefinitionSource,
		DefinitionKey:         item.Key,
		Key:                   item.Key,
		Name:                  item.Name,
		Enabled:               item.Enabled,
		Match:                 ensureJSONB(item.Match),
		Routes:                ensureJSONB(item.Routes),
		Priority:              priority,
		RepeatIntervalSeconds: repeat,
		Description:           item.Description,
	}
	return database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.AlertNotificationPolicy
		err := tx.Where("definition_source = ? AND definition_key = ?", alertNotificationDefinitionSource, item.Key).First(&existing).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if err == nil {
			return tx.Model(&existing).Updates(map[string]any{
				"key":                     policy.Key,
				"name":                    policy.Name,
				"enabled":                 policy.Enabled,
				"match":                   policy.Match,
				"routes":                  policy.Routes,
				"priority":                policy.Priority,
				"repeat_interval_seconds": policy.RepeatIntervalSeconds,
				"description":             policy.Description,
			}).Error
		}
		if err := tx.Omit("enabled").Create(&policy).Error; err != nil {
			return err
		}
		return tx.Model(&policy).UpdateColumn("enabled", policy.Enabled).Error
	})
}

func writeAlertNotificationChannelConfigFile(channel models.AlertNotificationChannel) error {
	alertNotificationConfigMu.Lock()
	defer alertNotificationConfigMu.Unlock()

	item := alertNotificationChannelConfigItem{
		Key:         channel.DefinitionKey,
		Name:        channel.Name,
		Type:        channel.Type,
		Enabled:     channel.Enabled,
		Config:      ensureJSONB(channel.Config),
		Description: channel.Description,
	}
	if item.Key == "" {
		item.Key = alertNotificationConfigKey(channel.Name, channel.ID, "alert-channel")
	}
	return saveAlertNotificationChannelConfigItem(item)
}

func writeAlertNotificationPolicyConfigFile(policy models.AlertNotificationPolicy) error {
	alertNotificationConfigMu.Lock()
	defer alertNotificationConfigMu.Unlock()

	item := alertNotificationPolicyConfigItem{
		Key:                   policy.DefinitionKey,
		Name:                  policy.Name,
		Enabled:               policy.Enabled,
		Match:                 ensureJSONB(policy.Match),
		Routes:                ensureJSONB(policy.Routes),
		Priority:              policy.Priority,
		RepeatIntervalSeconds: policy.RepeatIntervalSeconds,
		Description:           policy.Description,
	}
	if item.Key == "" {
		item.Key = alertNotificationConfigKey(policy.Name, policy.ID, "alert-notification-policy")
	}
	return saveAlertNotificationPolicyConfigItem(item)
}

func deleteAlertNotificationChannelConfigFile(key string) error {
	alertNotificationConfigMu.Lock()
	defer alertNotificationConfigMu.Unlock()

	dir, err := alertNotificationChannelConfigDir()
	if err != nil {
		return err
	}
	return removeConfigFile(dir, alertNotificationConfigFileName(key), "invalid alert notification channel key")
}

func deleteAlertNotificationPolicyConfigFile(key string) error {
	alertNotificationConfigMu.Lock()
	defer alertNotificationConfigMu.Unlock()

	dir, err := alertNotificationPolicyConfigDir()
	if err != nil {
		return err
	}
	return removeConfigFile(dir, alertNotificationConfigFileName(key), "invalid alert notification policy key")
}

func saveAlertNotificationChannelConfigItem(item alertNotificationChannelConfigItem) error {
	dir, err := alertNotificationChannelConfigDir()
	if err != nil {
		return err
	}
	return writeConfigJSONFile(dir, alertNotificationConfigFileName(item.Key), item)
}

func saveAlertNotificationPolicyConfigItem(item alertNotificationPolicyConfigItem) error {
	dir, err := alertNotificationPolicyConfigDir()
	if err != nil {
		return err
	}
	return writeConfigJSONFile(dir, alertNotificationConfigFileName(item.Key), item)
}

func alertNotificationChannelConfigDir() (string, error) {
	dir, err := config.ResolveConfigDir("alert-channels")
	if err != nil {
		return "", fmt.Errorf("resolve alert channel config dir failed: %w", err)
	}
	return dir, nil
}

func alertNotificationConfigKey(name string, id uint, fallbackPrefix string) string {
	return configKeyFromName(name, id, fallbackPrefix)
}

func alertNotificationConfigFileName(key string) string {
	return configFileNameForKey(key)
}

func alertNotificationPolicyConfigDir() (string, error) {
	dir, err := config.ResolveConfigDir("alert-notification-policies")
	if err != nil {
		return "", fmt.Errorf("resolve alert notification policy config dir failed: %w", err)
	}
	return dir, nil
}
