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
	ClusterIDs     []uint       `json:"cluster_ids"`
}

type DataSourceResponse struct {
	ID               uint             `json:"id"`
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
}

type DataSourceSyncResult struct {
	DataSourceID uint `json:"data_source_id"`
	Clusters     []struct {
		ClusterID uint   `json:"cluster_id"`
		Code      string `json:"code"`
		Online    int64  `json:"online"`
		Offline   int64  `json:"offline"`
		Total     int64  `json:"total"`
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
}

func ListDataSources(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.DataSource{}).Preload("Clusters")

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

	c.JSON(http.StatusOK, gin.H{"items": dataSourceResponses(dataSources), "total": total, "page": page, "page_size": pageSize})
}

func GetDataSource(c *gin.Context) {
	var dataSource models.DataSource
	if err := database.DB.Preload("Clusters").Where("id = ?", c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}

	c.JSON(http.StatusOK, dataSourceResponse(dataSource))
}

func CreateDataSource(c *gin.Context) {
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

	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&dataSource).Error; err != nil {
			return err
		}
		return replaceDataSourceClusters(tx, dataSource.ID, req.ClusterIDs)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create data source failed"})
		return
	}

	if err := database.DB.Preload("Clusters").First(&dataSource, dataSource.ID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source failed"})
		return
	}

	c.JSON(http.StatusCreated, dataSourceResponse(dataSource))
}

func UpdateDataSource(c *gin.Context) {
	var dataSource models.DataSource
	if err := database.DB.Where("id = ?", c.Param("id")).First(&dataSource).Error; err != nil {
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
	updated.LastCheckedAt = dataSource.LastCheckedAt
	updated.LastCheckMessage = dataSource.LastCheckMessage

	err = database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&updated).Error; err != nil {
			return err
		}
		return replaceDataSourceClusters(tx, updated.ID, req.ClusterIDs)
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update data source failed"})
		return
	}

	if err := database.DB.Preload("Clusters").First(&updated, updated.ID).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source failed"})
		return
	}

	c.JSON(http.StatusOK, dataSourceResponse(updated))
}

func DeleteDataSource(c *gin.Context) {
	var dataSource models.DataSource
	if err := database.DB.Where("id = ?", c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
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
	var dataSource models.DataSource
	if err := database.DB.Where("id = ?", c.Param("id")).First(&dataSource).Error; err != nil {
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
	var dataSource models.DataSource
	if err := database.DB.Preload("Clusters").Where("id = ?", c.Param("id")).First(&dataSource).Error; err != nil {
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
		config := metricProfileConfig(dataSource.ID, cluster.ID, 0, dataSource.Config)
		query := prometheusClusterQuery(config, cluster.Code)
		queryResult, err := queryPrometheus(c.Request.Context(), dataSource, query)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "cluster": cluster.Code})
			return
		}

		var online int64
		var offline int64
		for _, item := range queryResult.Data.Result {
			if prometheusSampleValue(item) > 0 {
				online++
			} else {
				offline++
			}
		}

		ttl := time.Duration(configInt(config, "cache_ttl_seconds", 120)) * time.Second
		summary := ClusterStatusSummary{
			ClusterID:  cluster.ID,
			Source:     "prometheus",
			ObservedAt: &now,
			StatusCounts: []ClusterStatusCount{
				{Status: "online", Count: online},
				{Status: "offline", Count: offline},
			},
			Metrics: models.JSONB{
				"target_count": online + offline,
				"query":        query,
			},
		}
		if err := cache.SetJSON(c.Request.Context(), cache.ClusterSummaryKey(cluster.ID), summary, ttl); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache cluster summary failed"})
			return
		}

		result.Clusters = append(result.Clusters, struct {
			ClusterID uint   `json:"cluster_id"`
			Code      string `json:"code"`
			Online    int64  `json:"online"`
			Offline   int64  `json:"offline"`
			Total     int64  `json:"total"`
		}{
			ClusterID: cluster.ID,
			Code:      cluster.Code,
			Online:    online,
			Offline:   offline,
			Total:     online + offline,
		})
	}

	c.JSON(http.StatusOK, result)
}

func DiscoverDataSourceNodes(c *gin.Context) {
	var dataSource models.DataSource
	if err := database.DB.Preload("Clusters").Where("id = ?", c.Param("id")).First(&dataSource).Error; err != nil {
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
		config := metricProfileConfig(dataSource.ID, cluster.ID, 0, dataSource.Config)
		query := prometheusClusterQuery(config, cluster.Code)
		queryResult, err := queryPrometheus(c.Request.Context(), dataSource, query)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "cluster": cluster.Code})
			return
		}

		discovered := aggregatePrometheusNodes(config, queryResult.Data.Result)
		var created int64
		var updated int64

		ttl := time.Duration(configInt(config, "cache_ttl_seconds", 120)) * time.Second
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
					ObservedAt: &now,
					Metrics: models.JSONB{
						"exporter_count": len(item.ExporterSet),
						"instances":      item.Instances,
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

func metricProfileConfig(dataSourceID uint, clusterID uint, nodeID uint, fallback models.JSONB) models.JSONB {
	var profile models.MetricProfile
	query := database.DB.Where("data_source_id = ? AND enabled = ?", dataSourceID, true)
	if nodeID > 0 {
		if err := query.Where("scope_type = ? AND node_id = ?", "node", nodeID).
			Order("priority ASC, id ASC").
			First(&profile).Error; err == nil {
			return mergeJSONB(fallback, profile.Config)
		}
	}
	if clusterID > 0 {
		if err := query.Where("scope_type = ? AND cluster_id = ?", "cluster", clusterID).
			Order("priority ASC, id ASC").
			First(&profile).Error; err == nil {
			return mergeJSONB(fallback, profile.Config)
		}
	}
	if err := query.Where("scope_type = ?", "global").
		Order("priority ASC, id ASC").
		First(&profile).Error; err == nil {
		return mergeJSONB(fallback, profile.Config)
	}
	return ensureJSONB(fallback)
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

func prometheusClusterQuery(config models.JSONB, clusterCode string) string {
	statusQuery := configString(config, "status_query", "up")
	clusterLabel := configString(config, "cluster_label", "cluster")

	if strings.Contains(statusQuery, "$cluster") {
		return strings.ReplaceAll(statusQuery, "$cluster", clusterCode)
	}
	if strings.Contains(statusQuery, "{") {
		return statusQuery
	}

	return fmt.Sprintf(`%s{%s="%s"}`, statusQuery, clusterLabel, clusterCode)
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

func aggregatePrometheusNodes(config models.JSONB, results []PrometheusQueryResult) map[string]*discoveredNode {
	instanceLabel := configString(config, "instance_label", "instance")
	roleLabel := configString(config, "role_label", "role")
	jobLabel := configString(config, "job_label", "job")

	nodes := make(map[string]*discoveredNode)
	for _, result := range results {
		instance := strings.TrimSpace(result.Metric[instanceLabel])
		hostname := hostnameFromInstance(instance)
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
		node.LastValue = value
		if value > 0 {
			node.Status = "online"
		}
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
		"instances":        item.Instances,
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
	for _, cluster := range dataSource.Clusters {
		clusterIDs = append(clusterIDs, cluster.ID)
	}

	return DataSourceResponse{
		ID:               dataSource.ID,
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
