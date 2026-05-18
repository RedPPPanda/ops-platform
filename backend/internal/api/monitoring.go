package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type MonitoringRangePoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

type MonitoringRangeSeries struct {
	Metric map[string]string      `json:"metric"`
	Points []MonitoringRangePoint `json:"points"`
}

type MonitoringRangeResponse struct {
	DataSourceID  uint                    `json:"data_source_id"`
	ClusterID     *uint                   `json:"cluster_id"`
	NodeID        *uint                   `json:"node_id"`
	RenderedQuery string                  `json:"rendered_query"`
	ResultType    string                  `json:"result_type"`
	Series        []MonitoringRangeSeries `json:"series"`
	Status        string                  `json:"status"`
	Message       string                  `json:"message"`
}

func QueryMonitoringRange(c *gin.Context) {
	query := strings.TrimSpace(c.Query("query"))
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "query is required"})
		return
	}

	start := strings.TrimSpace(c.Query("start"))
	end := strings.TrimSpace(c.Query("end"))
	step := strings.TrimSpace(c.Query("step"))
	if step == "" {
		step = "5m"
	}
	if start == "" || end == "" {
		now := time.Now()
		end = now.Format(time.RFC3339)
		start = now.Add(-time.Hour).Format(time.RFC3339)
	}

	dataSource, config, clusterID, nodeID, err := monitoringRangeDataSource(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}

	variables := monitoringRangeVariables(clusterID, nodeID, config)
	renderedQuery := renderMetricQueryWithVariables(query, variables)
	result, err := queryPrometheusRange(c.Request.Context(), dataSource, renderedQuery, start, end, step)
	response := MonitoringRangeResponse{
		DataSourceID:  dataSource.ID,
		ClusterID:     clusterID,
		NodeID:        nodeID,
		RenderedQuery: renderedQuery,
		ResultType:    result.Data.ResultType,
		Status:        "normal",
		Series:        []MonitoringRangeSeries{},
	}
	if err != nil {
		response.Status = "error"
		response.Message = err.Error()
		c.JSON(http.StatusOK, response)
		return
	}

	unit := strings.TrimSpace(c.Query("unit"))
	for _, item := range result.Data.Result {
		series := MonitoringRangeSeries{
			Metric: item.Metric,
			Points: []MonitoringRangePoint{},
		}
		for _, rawPoint := range item.Values {
			if len(rawPoint) < 2 {
				continue
			}
			timestamp, ok := prometheusRangeTimestamp(rawPoint[0])
			if !ok {
				continue
			}
			value, ok := prometheusRangeValue(rawPoint[1])
			if !ok {
				continue
			}
			value = normalizeMetricValue(unit, value)
			series.Points = append(series.Points, MonitoringRangePoint{Timestamp: timestamp, Value: value})
		}
		response.Series = append(response.Series, series)
	}

	c.JSON(http.StatusOK, response)
}

func monitoringRangeDataSource(c *gin.Context) (models.DataSource, models.JSONB, *uint, *uint, error) {
	if rawNodeID := strings.TrimSpace(c.Query("node_id")); rawNodeID != "" {
		id, err := strconv.ParseUint(rawNodeID, 10, 64)
		if err != nil || id == 0 {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("invalid node_id")
		}
		var node models.Node
		if err := database.DB.Preload("Cluster").Where("id = ?", uint(id)).First(&node).Error; err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("node not found")
		}
		dataSource, config, ok, err := nodeMetricProfile(node)
		if err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, err
		}
		if !ok {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("node metric profile not found")
		}
		clusterID := node.ClusterID
		nodeID := node.ID
		return dataSource, config, &clusterID, &nodeID, nil
	}

	if raw := strings.TrimSpace(c.Query("data_source_id")); raw != "" {
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("invalid data_source_id")
		}
		var dataSource models.DataSource
		if err := database.DB.Where("id = ?", uint(id)).First(&dataSource).Error; err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("data source not found")
		}
		return dataSource, dataSource.Config, nil, nil, nil
	}

	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("cluster_id, node_id or data_source_id is required")
	}
	id, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || id == 0 {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("invalid cluster_id")
	}

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", uint(id)).First(&cluster).Error; err != nil {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("cluster not found")
	}
	dataSource, config, ok, err := clusterMetricProfile(cluster)
	if err != nil {
		return models.DataSource{}, models.JSONB{}, nil, nil, err
	}
	if !ok {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("cluster metric profile not found")
	}

	clusterID := cluster.ID
	return dataSource, config, &clusterID, nil, nil
}

func monitoringRangeVariables(clusterID *uint, nodeID *uint, config models.JSONB) map[string]string {
	variables := map[string]string{}
	for key, value := range configStringMap(configObjectFromJSONB(config, "variables")) {
		variables[key] = value
	}
	if nodeID != nil && *nodeID > 0 {
		var node models.Node
		if err := database.DB.Preload("Cluster").Where("id = ?", *nodeID).First(&node).Error; err == nil {
			instance := firstNodeInstance(node)
			variables["node"] = node.Hostname
			variables["hostname"] = node.Hostname
			variables["instance"] = instance
			mergeMetricLabelAliasVariables(variables, config, node.Hostname, instance)
			mergeMetricVariables(variables, node.Labels)
			mergeMetricVariables(variables, node.Metadata)
			variables["cluster"] = node.Cluster.Code
			variables["cluster_code"] = node.Cluster.Code
			variables["cluster_name"] = node.Cluster.Name
			mergeMetricVariables(variables, node.Cluster.Labels)
			mergeMetricVariables(variables, node.Cluster.Metadata)
			return variables
		}
	}
	if clusterID == nil || *clusterID == 0 {
		return variables
	}

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", *clusterID).First(&cluster).Error; err != nil {
		return variables
	}
	variables["cluster"] = cluster.Code
	variables["cluster_code"] = cluster.Code
	variables["cluster_name"] = cluster.Name
	mergeMetricVariables(variables, cluster.Labels)
	mergeMetricVariables(variables, cluster.Metadata)
	return variables
}

func prometheusRangeTimestamp(raw any) (time.Time, bool) {
	switch value := raw.(type) {
	case float64:
		seconds := int64(value)
		nanos := int64((value - float64(seconds)) * 1e9)
		return time.Unix(seconds, nanos), true
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return time.Time{}, false
		}
		seconds := int64(parsed)
		nanos := int64((parsed - float64(seconds)) * 1e9)
		return time.Unix(seconds, nanos), true
	default:
		return time.Time{}, false
	}
}

func prometheusRangeValue(raw any) (float64, bool) {
	switch value := raw.(type) {
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		return parsed, err == nil
	case float64:
		return value, true
	default:
		return 0, false
	}
}

type invalidQueryError string

func (err invalidQueryError) Error() string {
	return string(err)
}

func errInvalidQuery(message string) error {
	return invalidQueryError(message)
}
