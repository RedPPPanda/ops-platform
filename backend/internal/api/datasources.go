package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type DataSourceRequest struct {
	Name           string       `json:"name" binding:"required"`
	Type           string       `json:"type" binding:"required"`
	URL            string       `json:"url" binding:"required"`
	AuthType       string       `json:"auth_type"`
	Username       string       `json:"username"`
	Password       string       `json:"password"`
	Token          string       `json:"token"`
	TimeoutSeconds int          `json:"timeout_seconds"`
	Status         string       `json:"status"`
	Description    string       `json:"description"`
	Config         models.JSONB `json:"config"`
	ClusterCodes   []string     `json:"cluster_codes"`
}

type DataSourceResponse struct {
	ID               uint             `json:"id"`
	DefinitionSource string           `json:"definition_source"`
	DefinitionKey    string           `json:"definition_key"`
	Name             string           `json:"name"`
	Type             string           `json:"type"`
	URL              string           `json:"url"`
	AuthType         string           `json:"auth_type"`
	Username         string           `json:"username,omitempty"`
	SecretSet        bool             `json:"secret_set"`
	TimeoutSeconds   int              `json:"timeout_seconds"`
	Status           string           `json:"status"`
	Description      string           `json:"description"`
	Config           models.JSONB     `json:"config"`
	ClusterIDs       []uint           `json:"cluster_ids"`
	ClusterCodes     []string         `json:"cluster_codes"`
	Clusters         []models.Cluster `json:"clusters,omitempty"`
	LastCheckedAt    *time.Time       `json:"last_checked_at"`
	LastCheckMessage string           `json:"last_check_message"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
}

type PrometheusQueryResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string                  `json:"resultType"`
		Result     []PrometheusQueryResult `json:"result"`
	} `json:"data"`
	Error string `json:"error"`
}

type PrometheusQueryResult struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value"`
	Values [][]any           `json:"values"`
}

type DataSourceSyncResult struct {
	DataSourceID uint `json:"data_source_id"`
	Clusters     []struct {
		ClusterID    uint                 `json:"cluster_id"`
		Code         string               `json:"code"`
		Online       int64                `json:"online"`
		Stale        int64                `json:"stale"`
		Offline      int64                `json:"offline"`
		Total        int64                `json:"total"`
		StatusCounts []ClusterStatusCount `json:"status_counts"`
	} `json:"clusters"`
}

type DataSourceDiscoverResult struct {
	DataSourceID uint `json:"data_source_id"`
	Clusters     []struct {
		ClusterID uint   `json:"cluster_id"`
		Code      string `json:"code"`
		Created   int64  `json:"created"`
		Updated   int64  `json:"updated"`
		Total     int64  `json:"total"`
	} `json:"clusters"`
}

type discoveredNode struct {
	Hostname    string
	Role        string
	Status      string
	ExporterSet map[string]struct{}
	Jobs        map[string]struct{}
	Instances   []string
	LastValue   float64
	ObservedAt  *time.Time
}

func ListDataSources(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.DataSource{}).Preload("Clusters").Where("definition_source = ?", dataSourceDefinitionSource)

	if dataSourceType := strings.TrimSpace(c.Query("type")); dataSourceType != "" {
		query = query.Where("type = ?", dataSourceType)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name ILIKE ? OR url ILIKE ?", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count data sources failed"})
		return
	}

	var dataSources []models.DataSource
	if err := query.Order("id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&dataSources).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list data sources failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"items":         dataSourceResponses(dataSources),
		"total":         total,
		"page":          page,
		"page_size":     pageSize,
		"config_status": configStatusForDir("data source", dataSourceConfigDir),
	})
}

func GetDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Preload("Clusters").Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}

	c.JSON(http.StatusOK, dataSourceResponse(dataSource))
}

func CreateDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var req DataSourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	dataSource, err := dataSourceFromRequest(req, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	dataSource.DefinitionSource = dataSourceDefinitionSource
	dataSource.DefinitionKey = dataSourceConfigKey(dataSource.Name, 0)
	var existingCount int64
	if err := database.DB.Model(&models.DataSource{}).Where("definition_source = ? AND definition_key = ?", dataSourceDefinitionSource, dataSource.DefinitionKey).Count(&existingCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check data source config failed"})
		return
	}
	if existingCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source config key already exists"})
		return
	}

	clusterIDs, err := dataSourceClusterIDsFromCodes(req.ClusterCodes)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&dataSource).Error; err != nil {
			return err
		}
		return replaceDataSourceClusters(tx, dataSource.ID, clusterIDs)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create data source failed"})
		return
	}

	if err := database.DB.Preload("Clusters").First(&dataSource, dataSource.ID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source failed"})
		return
	}
	if dataSource.DefinitionKey == "" || dataSource.DefinitionKey == "datasource-0" {
		dataSource.DefinitionKey = dataSourceConfigKey(dataSource.Name, dataSource.ID)
		_ = database.DB.Model(&dataSource).Updates(map[string]any{"definition_source": dataSourceDefinitionSource, "definition_key": dataSource.DefinitionKey}).Error
	}
	if err := writeDataSourceConfigFile(dataSource, req.ClusterCodes); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write data source config failed"})
		return
	}

	c.JSON(http.StatusCreated, dataSourceResponse(dataSource))
}

func UpdateDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}

	var req DataSourceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	updated, err := dataSourceFromRequest(req, &dataSource)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	updated.ID = dataSource.ID
	updated.CreatedAt = dataSource.CreatedAt
	updated.DefinitionSource = dataSourceDefinitionSource
	updated.DefinitionKey = defaultString(dataSource.DefinitionKey, dataSourceConfigKey(updated.Name, updated.ID))
	updated.LastCheckedAt = dataSource.LastCheckedAt
	updated.LastCheckMessage = dataSource.LastCheckMessage

	clusterIDs, err := dataSourceClusterIDsFromCodes(req.ClusterCodes)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&updated).Error; err != nil {
			return err
		}
		return replaceDataSourceClusters(tx, updated.ID, clusterIDs)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update data source failed"})
		return
	}

	if err := database.DB.Preload("Clusters").First(&updated, updated.ID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source failed"})
		return
	}
	if err := writeDataSourceConfigFile(updated, req.ClusterCodes); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write data source config failed"})
		return
	}

	c.JSON(http.StatusOK, dataSourceResponse(updated))
}

func DeleteDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}
	if err := deleteDataSourceConfigFile(dataSource.DefinitionKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete data source config failed"})
		return
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("data_source_id = ?", dataSource.ID).Delete(&models.DataSourceCluster{}).Error; err != nil {
			return err
		}
		return tx.Delete(&dataSource).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete data source failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func CheckDataSource(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}

	status, message := checkPrometheus(c.Request.Context(), dataSource)
	now := time.Now()
	dataSource.Status = status
	dataSource.LastCheckedAt = &now
	dataSource.LastCheckMessage = message

	if err := database.DB.Save(&dataSource).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "save check result failed"})
		return
	}

	c.JSON(http.StatusOK, dataSourceResponse(dataSource))
}

func SyncDataSourceStatus(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Preload("Clusters").Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}
	if len(dataSource.Clusters) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source has no bound clusters"})
		return
	}

	result := DataSourceSyncResult{DataSourceID: dataSource.ID}
	now := time.Now()

	for _, cluster := range dataSource.Clusters {
		config := ensureJSONB(dataSource.Config)
		query := prometheusClusterQuery(config, cluster.Code)
		if strings.TrimSpace(query) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "datasource discovery query is not configured", "cluster": cluster.Code})
			return
		}
		queryResult, err := queryPrometheus(c.Request.Context(), dataSource, query)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "cluster": cluster.Code})
			return
		}

		staleAfter, offlineAfter := freshnessDurations(config)
		statusCounts := map[string]int64{"online": 0, "stale": 0, "offline": 0}
		for _, item := range queryResult.Data.Result {
			status := observedTargetStatus(prometheusSampleValue(item), prometheusSampleTimestamp(item), now, staleAfter, offlineAfter)
			statusCounts[status]++
		}

		counts := clusterStatusCounts(statusCounts)
		total := statusCounts["online"] + statusCounts["stale"] + statusCounts["offline"]
		ttl := monitoringConfigCacheTTL(config, 120)
		summary := ClusterStatusSummary{
			ClusterID:    cluster.ID,
			Source:       "prometheus",
			ObservedAt:   &now,
			StatusCounts: counts,
			Metrics: models.JSONB{
				"target_count":          total,
				"query":                 query,
				"stale_after_seconds":   int(staleAfter.Seconds()),
				"offline_after_seconds": int(offlineAfter.Seconds()),
			},
		}
		if err := cache.SetJSON(c.Request.Context(), cache.ClusterSummaryKey(cluster.ID), summary, ttl); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache cluster summary failed"})
			return
		}

		result.Clusters = append(result.Clusters, struct {
			ClusterID    uint                 `json:"cluster_id"`
			Code         string               `json:"code"`
			Online       int64                `json:"online"`
			Stale        int64                `json:"stale"`
			Offline      int64                `json:"offline"`
			Total        int64                `json:"total"`
			StatusCounts []ClusterStatusCount `json:"status_counts"`
		}{
			ClusterID:    cluster.ID,
			Code:         cluster.Code,
			Online:       statusCounts["online"],
			Stale:        statusCounts["stale"],
			Offline:      statusCounts["offline"],
			Total:        total,
			StatusCounts: counts,
		})
	}

	c.JSON(http.StatusOK, result)
}

func DiscoverDataSourceNodes(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Preload("Clusters").Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}
	if len(dataSource.Clusters) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source has no bound clusters"})
		return
	}

	result := DataSourceDiscoverResult{DataSourceID: dataSource.ID}
	now := time.Now()

	for _, cluster := range dataSource.Clusters {
		config := ensureJSONB(dataSource.Config)
		query := prometheusClusterQuery(config, cluster.Code)
		if strings.TrimSpace(query) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "datasource discovery query is not configured", "cluster": cluster.Code})
			return
		}
		queryResult, err := queryPrometheus(c.Request.Context(), dataSource, query)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "cluster": cluster.Code})
			return
		}

		staleAfter, offlineAfter := freshnessDurations(config)
		discovered := aggregatePrometheusNodes(config, queryResult.Data.Result, now, staleAfter, offlineAfter)
		var created int64
		var updated int64

		ttl := monitoringConfigCacheTTL(config, 120)
		err = database.DB.Transaction(func(tx *gorm.DB) error {
			for _, item := range discovered {
				node, isCreated, err := upsertDiscoveredNode(tx, cluster.ID, item, now)
				if err != nil {
					return err
				}
				if isCreated {
					created++
				} else {
					updated++
				}

				snapshot := NodeStatusSnapshot{
					NodeID:     node.ID,
					ClusterID:  cluster.ID,
					Hostname:   node.Hostname,
					Status:     node.Status,
					Source:     "prometheus",
					ObservedAt: item.ObservedAt,
					Metrics: models.JSONB{
						"exporter_count":        len(item.ExporterSet),
						"instances":             item.Instances,
						"last_value":            item.LastValue,
						"stale_after_seconds":   int(staleAfter.Seconds()),
						"offline_after_seconds": int(offlineAfter.Seconds()),
					},
				}
				if err := cache.SetJSON(c.Request.Context(), cache.NodeStatusKey(node.ID), snapshot, ttl); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "discover nodes failed", "detail": err.Error()})
			return
		}

		result.Clusters = append(result.Clusters, struct {
			ClusterID uint   `json:"cluster_id"`
			Code      string `json:"code"`
			Created   int64  `json:"created"`
			Updated   int64  `json:"updated"`
			Total     int64  `json:"total"`
		}{
			ClusterID: cluster.ID,
			Code:      cluster.Code,
			Created:   created,
			Updated:   updated,
			Total:     int64(len(discovered)),
		})
	}

	c.JSON(http.StatusOK, result)
}

func dataSourceFromRequest(req DataSourceRequest, existing *models.DataSource) (models.DataSource, error) {
	dataSourceType := strings.ToLower(defaultString(req.Type, "prometheus"))
	if dataSourceType != "prometheus" {
		return models.DataSource{}, fmt.Errorf("unsupported data source type")
	}

	dataSourceURL := strings.TrimSpace(req.URL)
	if err := validateHTTPURL(dataSourceURL); err != nil {
		return models.DataSource{}, err
	}

	authType := strings.ToLower(defaultString(req.AuthType, "none"))
	if authType != "none" && authType != "basic" && authType != "bearer" {
		return models.DataSource{}, fmt.Errorf("unsupported auth type")
	}

	timeoutSeconds := req.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 5
	}
	if timeoutSeconds > 60 {
		timeoutSeconds = 60
	}

	password := strings.TrimSpace(req.Password)
	token := strings.TrimSpace(req.Token)
	if existing != nil {
		if password == "" {
			password = existing.Password
		}
		if token == "" {
			token = existing.Token
		}
	}

	return models.DataSource{
		Name:           strings.TrimSpace(req.Name),
		Type:           dataSourceType,
		URL:            strings.TrimRight(dataSourceURL, "/"),
		AuthType:       authType,
		Username:       strings.TrimSpace(req.Username),
		Password:       password,
		Token:          token,
		TimeoutSeconds: timeoutSeconds,
		Status:         defaultString(req.Status, "unknown"),
		Description:    strings.TrimSpace(req.Description),
		Config:         ensureJSONB(req.Config),
	}, nil
}

func replaceDataSourceClusters(tx *gorm.DB, dataSourceID uint, clusterIDs []uint) error {
	if err := tx.Where("data_source_id = ?", dataSourceID).Delete(&models.DataSourceCluster{}).Error; err != nil {
		return err
	}

	for _, clusterID := range uniqueUint(clusterIDs) {
		if !clusterExists(clusterID) {
			return fmt.Errorf("cluster not found")
		}
		binding := models.DataSourceCluster{DataSourceID: dataSourceID, ClusterID: clusterID}
		if err := tx.Create(&binding).Error; err != nil {
			return err
		}
	}

	return nil
}

func dataSourceClusterIDsFromCodes(codes []string) ([]uint, error) {
	ids := []uint{}
	seen := map[uint]struct{}{}
	for _, code := range codes {
		id, err := clusterIDByCode(code)
		if err != nil {
			return nil, err
		}
		if id == nil {
			continue
		}
		if _, ok := seen[*id]; ok {
			continue
		}
		ids = append(ids, *id)
		seen[*id] = struct{}{}
	}
	return ids, nil
}

func checkPrometheus(ctx context.Context, dataSource models.DataSource) (string, string) {
	if dataSource.Type != "prometheus" {
		return "unhealthy", "unsupported data source type"
	}

	timeout := time.Duration(dataSource.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	endpoint := dataSource.URL + "/api/v1/query?query=up"
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "unhealthy", err.Error()
	}
	applyDataSourceAuth(req, dataSource)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "unhealthy", err.Error()
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return "unhealthy", fmt.Sprintf("prometheus returned status %d", resp.StatusCode)
	}

	return "healthy", "ok"
}

func queryPrometheus(ctx context.Context, dataSource models.DataSource, query string) (PrometheusQueryResponse, error) {
	var decoded PrometheusQueryResponse

	timeout := time.Duration(dataSource.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	endpoint := dataSource.URL + "/api/v1/query?query=" + url.QueryEscape(query)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return decoded, err
	}
	applyDataSourceAuth(req, dataSource)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return decoded, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return decoded, fmt.Errorf("prometheus returned status %d", resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return decoded, err
	}
	if decoded.Status != "success" {
		if decoded.Error != "" {
			return decoded, errors.New(decoded.Error)
		}
		return decoded, fmt.Errorf("prometheus query failed")
	}

	return decoded, nil
}

func queryPrometheusRange(ctx context.Context, dataSource models.DataSource, query string, start string, end string, step string) (PrometheusQueryResponse, error) {
	var decoded PrometheusQueryResponse

	timeout := time.Duration(dataSource.TimeoutSeconds) * time.Second
	if timeout < 30*time.Second {
		timeout = 30 * time.Second
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	values := url.Values{}
	values.Set("query", query)
	values.Set("start", start)
	values.Set("end", end)
	values.Set("step", step)

	endpoint := dataSource.URL + "/api/v1/query_range?" + values.Encode()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return decoded, err
	}
	applyDataSourceAuth(req, dataSource)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
			return decoded, fmt.Errorf("prometheus query_range timeout")
		}
		return decoded, fmt.Errorf("prometheus query_range request failed")
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return decoded, fmt.Errorf("prometheus returned status %d", resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return decoded, err
	}
	if decoded.Status != "success" {
		if decoded.Error != "" {
			return decoded, errors.New(decoded.Error)
		}
		return decoded, fmt.Errorf("prometheus query_range failed")
	}

	return decoded, nil
}

func prometheusClusterQuery(config models.JSONB, clusterCode string) string {
	statusQuery := statusQuery(config)
	clusterLabel := metricLabelName(config, "cluster", "cluster")

	if statusQuery == "" || statusQuery == "up" {
		return prometheusDiscoveryQueryFromVariables(config, clusterCode, clusterLabel)
	}
	if strings.Contains(statusQuery, "$cluster") {
		return strings.ReplaceAll(statusQuery, "$cluster", clusterCode)
	}
	if strings.Contains(statusQuery, "{") {
		return statusQuery
	}

	return fmt.Sprintf(`%s{%s="%s"}`, statusQuery, clusterLabel, clusterCode)
}

func prometheusDiscoveryQueryFromVariables(config models.JSONB, clusterCode string, clusterLabel string) string {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return ""
	}
	var variables []models.PlatformVariable
	err := database.DB.
		Where("definition_source = ? AND enabled = ?", platformVariableDefinitionSource, true).
		Where("config->>'parameter_kind' = ?", "discovery_rule").
		Where("config->>'runtime_type' = ?", "datasource").
		Where("config->>'source_kind' = ?", "prometheus").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error
	if err != nil || len(variables) == 0 {
		return ""
	}
	parts := make([]string, 0, len(variables))
	for _, variable := range variables {
		query := configString(variable.Config, "query", "")
		if query == "" || !configBool(variable.Config, "display_enabled", true) {
			continue
		}
		rendered := renderMetricQueryWithVariables(query, map[string]string{
			"cluster":       clusterCode,
			"cluster_label": clusterLabel,
			"selector":      fmt.Sprintf(`%s="%s"`, clusterLabel, escapePrometheusLabelValue(clusterCode)),
		})
		if strings.TrimSpace(rendered) != "" {
			parts = append(parts, "("+rendered+")")
		}
	}
	return strings.Join(parts, " or ")
}

func prometheusSampleValue(item PrometheusQueryResult) float64 {
	if len(item.Value) < 2 {
		return 0
	}

	switch value := item.Value[1].(type) {
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return 0
		}
		return parsed
	case float64:
		return value
	default:
		return 0
	}
}

func prometheusSampleTimestamp(item PrometheusQueryResult) *time.Time {
	if len(item.Value) < 1 {
		return nil
	}

	var seconds float64
	switch value := item.Value[0].(type) {
	case float64:
		seconds = value
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil
		}
		seconds = parsed
	default:
		return nil
	}
	if seconds <= 0 {
		return nil
	}

	sec := int64(seconds)
	nsec := int64((seconds - float64(sec)) * 1e9)
	observedAt := time.Unix(sec, nsec).UTC()
	return &observedAt
}

func aggregatePrometheusNodes(config models.JSONB, results []PrometheusQueryResult, now time.Time, staleAfter time.Duration, offlineAfter time.Duration) map[string]*discoveredNode {
	instanceLabel := metricLabelName(config, "instance", "instance")
	nodeLabel := metricLabelName(config, "node", "node")
	roleLabel := metricLabelName(config, "role", "role")
	jobLabel := metricLabelName(config, "job", "job")

	nodes := make(map[string]*discoveredNode)
	for _, result := range results {
		instance := strings.TrimSpace(result.Metric[instanceLabel])
		hostname := strings.TrimSpace(result.Metric[nodeLabel])
		if hostname == "" {
			hostname = hostnameFromInstance(instance)
		}
		if hostname == "" {
			continue
		}

		node, ok := nodes[hostname]
		if !ok {
			node = &discoveredNode{
				Hostname:    hostname,
				Status:      "offline",
				ExporterSet: map[string]struct{}{},
				Jobs:        map[string]struct{}{},
				ObservedAt:  &now,
			}
			nodes[hostname] = node
		}

		role := strings.TrimSpace(result.Metric[roleLabel])
		if node.Role == "" && role != "" {
			node.Role = role
		}

		job := strings.TrimSpace(result.Metric[jobLabel])
		if job != "" {
			node.Jobs[job] = struct{}{}
		}
		if instance != "" {
			node.Instances = append(node.Instances, instance)
		}

		exporterKey := job
		if exporterKey == "" {
			exporterKey = instance
		}
		if exporterKey != "" {
			node.ExporterSet[exporterKey] = struct{}{}
		}

		value := prometheusSampleValue(result)
		observedAt := prometheusSampleTimestamp(result)
		node.LastValue = value
		if observedAt != nil && (node.ObservedAt == nil || observedAt.After(*node.ObservedAt)) {
			node.ObservedAt = observedAt
		}
		node.Status = mergeObservedStatus(node.Status, observedTargetStatus(value, observedAt, now, staleAfter, offlineAfter))
	}

	return nodes
}

func upsertDiscoveredNode(tx *gorm.DB, clusterID uint, item *discoveredNode, observedAt time.Time) (models.Node, bool, error) {
	var node models.Node
	err := tx.Where("cluster_id = ? AND hostname = ?", clusterID, item.Hostname).First(&node).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return node, false, err
	}

	metadata := models.JSONB{
		"discovery_source": "prometheus",
		"exporters":        sortedKeys(item.ExporterSet),
		"jobs":             sortedKeys(item.Jobs),
		"instances":        uniqueStrings(item.Instances),
	}

	role := item.Role
	if role == "" {
		role = "unknown"
	}

	if errors.Is(err, gorm.ErrRecordNotFound) {
		node = models.Node{
			ClusterID:      clusterID,
			Hostname:       item.Hostname,
			Role:           role,
			Status:         item.Status,
			LastObservedAt: &observedAt,
			Metadata:       metadata,
			Labels:         models.JSONB{},
		}
		if err := tx.Create(&node).Error; err != nil {
			return node, false, err
		}
		return node, true, nil
	}

	node.Role = role
	node.Status = item.Status
	node.LastObservedAt = &observedAt
	node.Metadata = mergeJSONB(node.Metadata, metadata)
	if err := tx.Save(&node).Error; err != nil {
		return node, false, err
	}
	return node, false, nil
}

func hostnameFromInstance(instance string) string {
	instance = strings.TrimSpace(instance)
	if instance == "" {
		return ""
	}

	host := instance
	if strings.Contains(host, "://") {
		parsed, err := url.Parse(host)
		if err == nil {
			host = parsed.Host
		}
	}
	if strings.Contains(host, ":") {
		host = strings.Split(host, ":")[0]
	}
	return strings.TrimSpace(host)
}

func sortedKeys(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func uniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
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
	sort.Strings(result)
	return result
}

func metricLabelName(config models.JSONB, semantic string, fallback string) string {
	if labelMapping, ok := configMap(config, "label_mapping"); ok {
		if value, ok := labelMapping[semantic].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}

	return configString(config, semantic+"_label", fallback)
}

func mergeMetricLabelAliasVariables(variables map[string]string, config models.JSONB, hostname string, instance string) {
	mapping := metricLabelMapping(config)
	for semantic, labelName := range mapping {
		switch semantic {
		case "node", "hostname":
			if labelName != "" {
				variables[labelName] = hostname
			}
		case "instance":
			if labelName != "" {
				variables[labelName] = instance
			}
		}
	}
}

func metricLabelMapping(config models.JSONB) map[string]string {
	result := map[string]string{
		"cluster":  metricLabelName(config, "cluster", "cluster"),
		"instance": metricLabelName(config, "instance", "instance"),
		"role":     metricLabelName(config, "role", "role"),
		"job":      metricLabelName(config, "job", "job"),
	}
	for key, value := range configStringMap(configObjectFromJSONB(config, "label_mapping")) {
		result[key] = value
	}
	return result
}

func configObjectFromJSONB(config models.JSONB, key string) models.JSONB {
	value, ok := config[key]
	if !ok || value == nil {
		return models.JSONB{}
	}
	switch typed := value.(type) {
	case map[string]any:
		return models.JSONB(typed)
	case models.JSONB:
		return typed
	default:
		return models.JSONB{}
	}
}

func configStringMap(config models.JSONB) map[string]string {
	result := map[string]string{}
	for key, value := range config {
		if text, ok := value.(string); ok && strings.TrimSpace(key) != "" && strings.TrimSpace(text) != "" {
			result[strings.TrimSpace(key)] = strings.TrimSpace(text)
		}
	}
	return result
}

func mergeMetricVariables(variables map[string]string, values models.JSONB) {
	for key, value := range ensureJSONB(values) {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				variables[key] = strings.TrimSpace(typed)
			}
		case float64:
			variables[key] = fmt.Sprintf("%g", typed)
		case int:
			variables[key] = fmt.Sprintf("%d", typed)
		case int64:
			variables[key] = fmt.Sprintf("%d", typed)
		case uint:
			variables[key] = fmt.Sprintf("%d", typed)
		case bool:
			variables[key] = fmt.Sprintf("%t", typed)
		}
	}
}

func statusQuery(config models.JSONB) string {
	if status, ok := configMap(config, "status"); ok {
		if value, ok := status["query"].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}

	return configString(config, "status_query", "up")
}

func monitoringConfigCacheTTL(config models.JSONB, fallbackSeconds int) time.Duration {
	seconds := nestedConfigInt(config, "status", "cache_ttl_seconds", configInt(config, "cache_ttl_seconds", fallbackSeconds))
	if seconds < 10 {
		seconds = 10
	}
	return time.Duration(seconds) * time.Second
}

func freshnessDurations(config models.JSONB) (time.Duration, time.Duration) {
	staleSeconds := nestedConfigInt(config, "status", "stale_after_seconds", configInt(config, "stale_after_seconds", 300))
	offlineSeconds := nestedConfigInt(config, "status", "offline_after_seconds", configInt(config, "offline_after_seconds", 900))
	if staleSeconds <= 0 {
		staleSeconds = 300
	}
	if offlineSeconds <= staleSeconds {
		offlineSeconds = staleSeconds * 3
	}
	return time.Duration(staleSeconds) * time.Second, time.Duration(offlineSeconds) * time.Second
}

func observedTargetStatus(value float64, observedAt *time.Time, now time.Time, staleAfter time.Duration, offlineAfter time.Duration) string {
	if value <= 0 {
		return "offline"
	}
	if observedAt == nil {
		return "stale"
	}
	age := now.Sub(*observedAt)
	if age > offlineAfter {
		return "offline"
	}
	if age > staleAfter {
		return "stale"
	}
	return "online"
}

func mergeObservedStatus(current string, next string) string {
	if statusRank(next) > statusRank(current) {
		return next
	}
	return current
}

func statusRank(status string) int {
	switch status {
	case "online":
		return 3
	case "stale":
		return 2
	case "offline":
		return 1
	default:
		return 0
	}
}

func clusterStatusCounts(values map[string]int64) []ClusterStatusCount {
	statuses := []string{"online", "stale", "offline"}
	counts := make([]ClusterStatusCount, 0, len(statuses))
	for _, status := range statuses {
		counts = append(counts, ClusterStatusCount{Status: status, Count: values[status]})
	}
	return counts
}

func mergeJSONB(base models.JSONB, extra models.JSONB) models.JSONB {
	merged := ensureJSONB(base)
	for key, value := range extra {
		merged[key] = value
	}
	return merged
}

func applyDataSourceAuth(req *http.Request, dataSource models.DataSource) {
	switch dataSource.AuthType {
	case "basic":
		req.SetBasicAuth(dataSource.Username, dataSource.Password)
	case "bearer":
		if dataSource.Token != "" {
			req.Header.Set("Authorization", "Bearer "+dataSource.Token)
		}
	}
}

func configString(config models.JSONB, key string, fallback string) string {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	typed, ok := value.(string)
	if !ok || strings.TrimSpace(typed) == "" {
		return fallback
	}
	return strings.TrimSpace(typed)
}

func configInt(config models.JSONB, key string, fallback int) int {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		parsed, err := strconv.Atoi(typed)
		if err != nil {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}

func nestedConfigInt(config models.JSONB, section string, key string, fallback int) int {
	value, ok := configMap(config, section)
	if !ok {
		return fallback
	}
	return configInt(value, key, fallback)
}

func configMap(config models.JSONB, key string) (models.JSONB, bool) {
	if config == nil {
		return nil, false
	}
	value, ok := config[key]
	if !ok || value == nil {
		return nil, false
	}

	switch typed := value.(type) {
	case models.JSONB:
		return typed, true
	case map[string]any:
		return models.JSONB(typed), true
	default:
		return nil, false
	}
}

func validateHTTPURL(value string) error {
	parsed, err := url.ParseRequestURI(value)
	if err != nil {
		return fmt.Errorf("invalid url")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("url must use http or https")
	}
	if parsed.Host == "" {
		return fmt.Errorf("url host required")
	}
	return nil
}

func dataSourceResponses(dataSources []models.DataSource) []DataSourceResponse {
	responses := make([]DataSourceResponse, 0, len(dataSources))
	for _, dataSource := range dataSources {
		responses = append(responses, dataSourceResponse(dataSource))
	}
	return responses
}

func dataSourceResponse(dataSource models.DataSource) DataSourceResponse {
	clusterIDs := make([]uint, 0, len(dataSource.Clusters))
	clusterCodes := make([]string, 0, len(dataSource.Clusters))
	for _, cluster := range dataSource.Clusters {
		clusterIDs = append(clusterIDs, cluster.ID)
		if strings.TrimSpace(cluster.Code) != "" {
			clusterCodes = append(clusterCodes, cluster.Code)
		}
	}

	return DataSourceResponse{
		ID:               dataSource.ID,
		DefinitionSource: dataSource.DefinitionSource,
		DefinitionKey:    dataSource.DefinitionKey,
		Name:             dataSource.Name,
		Type:             dataSource.Type,
		URL:              dataSource.URL,
		AuthType:         dataSource.AuthType,
		Username:         dataSource.Username,
		SecretSet:        dataSource.Password != "" || dataSource.Token != "",
		TimeoutSeconds:   dataSource.TimeoutSeconds,
		Status:           dataSource.Status,
		Description:      dataSource.Description,
		Config:           ensureJSONB(dataSource.Config),
		ClusterIDs:       clusterIDs,
		ClusterCodes:     clusterCodes,
		Clusters:         dataSource.Clusters,
		LastCheckedAt:    dataSource.LastCheckedAt,
		LastCheckMessage: dataSource.LastCheckMessage,
		CreatedAt:        dataSource.CreatedAt,
		UpdatedAt:        dataSource.UpdatedAt,
	}
}

func uniqueUint(values []uint) []uint {
	seen := make(map[uint]struct{}, len(values))
	result := make([]uint, 0, len(values))
	for _, value := range values {
		if value == 0 {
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
