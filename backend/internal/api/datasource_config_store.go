package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const dataSourceDefinitionSource = "config_file"

var dataSourceConfigMu sync.Mutex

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
	dataSourceConfigMu.Lock()
	defer dataSourceConfigMu.Unlock()
	return syncDataSourceConfigProjectionLocked()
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
	return nil
}

func loadDataSourceConfigFiles() ([]dataSourceConfigItem, error) {
	dir, err := dataSourceConfigDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []dataSourceConfigItem{}, nil
		}
		return nil, err
	}
	items := []dataSourceConfigItem{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		parsed, err := parseDataSourceConfigFile(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		for _, item := range parsed {
			item.Key = defaultString(strings.TrimSpace(item.Key), strings.TrimSuffix(entry.Name(), ".json"))
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Key < items[j].Key
	})
	return items, nil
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
			if err := tx.Save(&dataSource).Error; err != nil {
				return err
			}
		} else if err := tx.Create(&dataSource).Error; err != nil {
			return err
		}
		return replaceDataSourceClusters(tx, dataSource.ID, clusterIDs)
	})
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
	filename := dataSourceConfigFileName(key)
	if filename == "" {
		return fmt.Errorf("invalid data source key")
	}
	err = os.Remove(filepath.Join(dir, filename))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func saveDataSourceConfigItem(item dataSourceConfigItem) error {
	dir, err := dataSourceConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(filepath.Join(dir, dataSourceConfigFileName(item.Key)), data, 0o644)
}

func dataSourceConfigDir() (string, error) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("resolve data source config dir failed")
	}
	dir := filepath.Dir(currentFile)
	for i := 0; i < 4; i++ {
		candidate := filepath.Join(dir, "configs", "datasources")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		dir = filepath.Dir(dir)
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(currentFile)))), "configs", "datasources"), nil
}

func dataSourceConfigKey(name string, id uint) string {
	key := strings.ToLower(strings.TrimSpace(name))
	replacer := strings.NewReplacer(" ", "-", "_", "-", "/", "-", "\\", "-", ":", "-", ".", "-")
	key = replacer.Replace(key)
	key = strings.Trim(key, "-")
	if key == "" {
		key = fmt.Sprintf("datasource-%d", id)
	}
	return key
}

func dataSourceConfigFileName(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	key = strings.ReplaceAll(key, string(filepath.Separator), "-")
	return key + ".json"
}
