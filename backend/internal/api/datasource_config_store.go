package api

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const dataSourceDefinitionSource = "config_file"

var dataSourceConfigMu sync.Mutex
var dataSourceConfigLastSyncedAt time.Time

type dataSourceConfigItem struct {
	Key            string       `json:"key"`
	Name           string       `json:"name"`
	Type           string       `json:"type"`
	URL            string       `json:"url"`
	AuthType       string       `json:"auth_type"`
	Username       string       `json:"username,omitempty"`
	Password       string       `json:"password,omitempty"`
	Token          string       `json:"token,omitempty"`
	TimeoutSeconds int          `json:"timeout_seconds"`
	Description    string       `json:"description"`
	Config         models.JSONB `json:"config"`
	ClusterCodes   []string     `json:"cluster_codes"`
}

type dataSourceConfigPackage struct {
	Items []dataSourceConfigItem `json:"items"`
}

func syncDataSourceConfigProjection() error {
	return syncDataSourceConfigProjectionWithForce(false)
}

func forceSyncDataSourceConfigProjection() error {
	return syncDataSourceConfigProjectionWithForce(true)
}

func syncDataSourceConfigProjectionWithForce(force bool) error {
	dataSourceConfigMu.Lock()
	defer dataSourceConfigMu.Unlock()
	if !force && time.Since(dataSourceConfigLastSyncedAt) < configProjectionSyncInterval {
		return nil
	}
	err := syncDataSourceConfigProjectionLocked()
	recordConfigProjectionSync("datasources", err)
	return err
}

func SyncDataSourceConfigProjection() error {
	return syncDataSourceConfigProjection()
}

func syncDataSourceConfigProjectionLocked() error {
	items, err := loadDataSourceConfigFiles()
	if err != nil {
		return err
	}
	desired := map[string]struct{}{}
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" {
			return fmt.Errorf("data source key is required")
		}
		if _, exists := desired[item.Key]; exists {
			return fmt.Errorf("duplicate data source key: %s", item.Key)
		}
		desired[item.Key] = struct{}{}
		if err := upsertDataSourceConfigProjection(item); err != nil {
			return err
		}
	}

	var current []models.DataSource
	if err := database.DB.Where("definition_source = ?", dataSourceDefinitionSource).Find(&current).Error; err != nil {
		return err
	}
	for _, item := range current {
		if _, ok := desired[item.DefinitionKey]; ok {
			continue
		}
		if err := database.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("data_source_id = ?", item.ID).Delete(&models.DataSourceCluster{}).Error; err != nil {
				return err
			}
			if err := tx.Exec("DELETE FROM metric_profiles WHERE data_source_id = ?", item.ID).Error; err != nil {
				return err
			}
			return tx.Delete(&item).Error
		}); err != nil {
			return err
		}
	}
	dataSourceConfigLastSyncedAt = time.Now()
	return nil
}

func loadDataSourceConfigFiles() ([]dataSourceConfigItem, error) {
	dir, err := dataSourceConfigDir()
	if err != nil {
		return nil, err
	}
	return loadConfigItemsFromDir(dir, parseDataSourceConfigFile, func(item dataSourceConfigItem) string {
		return item.Key
	}, func(item dataSourceConfigItem, defaultKey string) dataSourceConfigItem {
		item.Key = defaultString(strings.TrimSpace(item.Key), defaultKey)
		return item
	})
}

func parseDataSourceConfigFile(data []byte) ([]dataSourceConfigItem, error) {
	var single dataSourceConfigItem
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Name) != "" {
		return []dataSourceConfigItem{single}, nil
	}
	var items []dataSourceConfigItem
	if err := json.Unmarshal(data, &items); err == nil {
		return items, nil
	}
	var payload dataSourceConfigPackage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func upsertDataSourceConfigProjection(item dataSourceConfigItem) error {
	item.URL = resolveConfigEnvString(item.URL)
	item.Username = resolveConfigEnvString(item.Username)
	item.Password = resolveConfigEnvString(item.Password)
	item.Token = resolveConfigEnvString(item.Token)

	clusterIDs, err := dataSourceClusterIDsFromCodes(item.ClusterCodes)
	if err != nil {
		return err
	}
	req := DataSourceRequest{
		Name:           item.Name,
		Type:           item.Type,
		URL:            item.URL,
		AuthType:       item.AuthType,
		Username:       item.Username,
		Password:       item.Password,
		Token:          item.Token,
		TimeoutSeconds: item.TimeoutSeconds,
		Description:    item.Description,
		Config:         item.Config,
		ClusterCodes:   item.ClusterCodes,
	}
	dataSource, err := dataSourceFromRequest(req, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", item.Key, err)
	}
	dataSource.DefinitionSource = dataSourceDefinitionSource
	dataSource.DefinitionKey = item.Key
	dataSource.Status = "unknown"

	return database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.DataSource
		err := tx.Where("definition_source = ? AND definition_key = ?", dataSourceDefinitionSource, item.Key).First(&existing).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if err == nil {
			dataSource.ID = existing.ID
			dataSource.CreatedAt = existing.CreatedAt
			dataSource.Status = existing.Status
			dataSource.LastCheckedAt = existing.LastCheckedAt
			dataSource.LastCheckMessage = existing.LastCheckMessage
			if item.Password == "" {
				dataSource.Password = existing.Password
			}
			if item.Token == "" {
				dataSource.Token = existing.Token
			}
			if dataSourceConfigProjectionEqual(existing, dataSource) {
				sameClusters, err := dataSourceClusterProjectionEqual(tx, existing.ID, clusterIDs)
				if err != nil {
					return err
				}
				if sameClusters {
					return nil
				}
			}
			if err := tx.Save(&dataSource).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&dataSource).Error; err != nil {
			return err
		}
		return replaceDataSourceClusters(tx, dataSource.ID, clusterIDs)
	})
}

func dataSourceConfigProjectionEqual(existing models.DataSource, next models.DataSource) bool {
	return strings.TrimSpace(existing.DefinitionSource) == strings.TrimSpace(next.DefinitionSource) &&
		strings.TrimSpace(existing.DefinitionKey) == strings.TrimSpace(next.DefinitionKey) &&
		strings.TrimSpace(existing.Name) == strings.TrimSpace(next.Name) &&
		strings.TrimSpace(existing.Type) == strings.TrimSpace(next.Type) &&
		strings.TrimSpace(existing.URL) == strings.TrimSpace(next.URL) &&
		strings.TrimSpace(existing.AuthType) == strings.TrimSpace(next.AuthType) &&
		strings.TrimSpace(existing.Username) == strings.TrimSpace(next.Username) &&
		strings.TrimSpace(existing.Password) == strings.TrimSpace(next.Password) &&
		strings.TrimSpace(existing.Token) == strings.TrimSpace(next.Token) &&
		existing.TimeoutSeconds == next.TimeoutSeconds &&
		strings.TrimSpace(existing.Status) == strings.TrimSpace(next.Status) &&
		strings.TrimSpace(existing.Description) == strings.TrimSpace(next.Description) &&
		reflect.DeepEqual(ensureJSONB(existing.Config), ensureJSONB(next.Config))
}

func dataSourceClusterProjectionEqual(tx *gorm.DB, dataSourceID uint, expected []uint) (bool, error) {
	var rows []models.DataSourceCluster
	if err := tx.Where("data_source_id = ?", dataSourceID).Find(&rows).Error; err != nil {
		return false, err
	}
	if len(rows) != len(expected) {
		return false, nil
	}
	seen := map[uint]struct{}{}
	for _, row := range rows {
		seen[row.ClusterID] = struct{}{}
	}
	for _, id := range expected {
		if _, ok := seen[id]; !ok {
			return false, nil
		}
	}
	return true, nil
}

func writeDataSourceConfigFile(dataSource models.DataSource, clusterCodes []string) error {
	dataSourceConfigMu.Lock()
	defer dataSourceConfigMu.Unlock()

	item := dataSourceConfigItem{
		Key:            dataSource.DefinitionKey,
		Name:           dataSource.Name,
		Type:           dataSource.Type,
		URL:            dataSource.URL,
		AuthType:       dataSource.AuthType,
		Username:       dataSource.Username,
		Password:       dataSource.Password,
		Token:          dataSource.Token,
		TimeoutSeconds: dataSource.TimeoutSeconds,
		Description:    dataSource.Description,
		Config:         ensureJSONB(dataSource.Config),
		ClusterCodes:   uniqueStrings(clusterCodes),
	}
	if item.Key == "" {
		item.Key = dataSourceConfigKey(dataSource.Name, dataSource.ID)
	}
	if item.AuthType == "none" {
		item.Password = ""
		item.Token = ""
	}
	if item.AuthType == "basic" {
		item.Token = ""
	}
	if item.AuthType == "bearer" {
		item.Password = ""
	}
	return saveDataSourceConfigItem(item)
}

func deleteDataSourceConfigFile(key string) error {
	dataSourceConfigMu.Lock()
	defer dataSourceConfigMu.Unlock()

	dir, err := dataSourceConfigDir()
	if err != nil {
		return err
	}
	return removeConfigFile(dir, dataSourceConfigFileName(key), "invalid data source key")
}

func saveDataSourceConfigItem(item dataSourceConfigItem) error {
	dir, err := dataSourceConfigDir()
	if err != nil {
		return err
	}
	return writeConfigJSONFile(dir, dataSourceConfigFileName(item.Key), item)
}

func dataSourceConfigDir() (string, error) {
	dir, err := config.ResolveConfigDir("datasources")
	if err != nil {
		return "", fmt.Errorf("resolve data source config dir failed: %w", err)
	}
	return dir, nil
}

func dataSourceConfigKey(name string, id uint) string {
	return configKeyFromName(name, id, "datasource")
}

func dataSourceConfigFileName(key string) string {
	return configFileNameForKey(key)
}
