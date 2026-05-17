package api

import (
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type ClusterRequest struct {
	Name           string       `json:"name" binding:"required"`
	Code           string       `json:"code" binding:"required"`
	Type           string       `json:"type" binding:"required"`
	Environment    string       `json:"environment"`
	Status         string       `json:"status"`
	Endpoint       string       `json:"endpoint"`
	DataSourceType string       `json:"data_source_type"`
	Description    string       `json:"description"`
	Labels         models.JSONB `json:"labels"`
	Metadata       models.JSONB `json:"metadata"`
}

type NodeRequest struct {
	ClusterID    uint         `json:"cluster_id" binding:"required"`
	Hostname     string       `json:"hostname" binding:"required"`
	ManagementIP string       `json:"management_ip"`
	ServiceIP    string       `json:"service_ip"`
	Role         string       `json:"role"`
	Status       string       `json:"status"`
	CPUCoreCount int          `json:"cpu_core_count"`
	MemoryGB     int          `json:"memory_gb"`
	GPUCount     int          `json:"gpu_count"`
	OS           string       `json:"os"`
	Kernel       string       `json:"kernel"`
	Arch         string       `json:"arch"`
	Description  string       `json:"description"`
	Labels       models.JSONB `json:"labels"`
	Metadata     models.JSONB `json:"metadata"`
}

type ClusterStatusCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type ClusterRoleCount struct {
	Role  string `json:"role"`
	Count int64  `json:"count"`
}

type ClusterCapacity struct {
	NodeCount int64 `json:"node_count"`
	CPUCore   int64 `json:"cpu_core"`
	MemoryGB  int64 `json:"memory_gb"`
	GPUCount  int64 `json:"gpu_count"`
}

type ClusterDetailResponse struct {
	Cluster      models.Cluster       `json:"cluster"`
	Capacity     ClusterCapacity      `json:"capacity"`
	StatusCounts []ClusterStatusCount `json:"status_counts"`
	RoleCounts   []ClusterRoleCount   `json:"role_counts"`
}

type NodeStatusSnapshot struct {
	NodeID     uint         `json:"node_id"`
	ClusterID  uint         `json:"cluster_id"`
	Hostname   string       `json:"hostname"`
	Status     string       `json:"status"`
	Source     string       `json:"source"`
	ObservedAt *time.Time   `json:"observed_at"`
	Message    string       `json:"message"`
	Metrics    models.JSONB `json:"metrics"`
}

type ClusterStatusSummary struct {
	ClusterID    uint                 `json:"cluster_id"`
	Source       string               `json:"source"`
	ObservedAt   *time.Time           `json:"observed_at"`
	StatusCounts []ClusterStatusCount `json:"status_counts"`
	Metrics      models.JSONB         `json:"metrics"`
}

func ListClusters(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.Cluster{})

	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name ILIKE ? OR code ILIKE ?", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count clusters failed"})
		return
	}

	var clusters []models.Cluster
	if err := query.Order("id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&clusters).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list clusters failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": clusters, "total": total, "page": page, "page_size": pageSize})
}

func GetCluster(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var capacity ClusterCapacity
	if err := database.DB.Model(&models.Node{}).
		Select("COUNT(*) AS node_count, COALESCE(SUM(cpu_core_count), 0) AS cpu_core, COALESCE(SUM(memory_gb), 0) AS memory_gb, COALESCE(SUM(gpu_count), 0) AS gpu_count").
		Where("cluster_id = ?", cluster.ID).
		Scan(&capacity).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster capacity failed"})
		return
	}

	var statusCounts []ClusterStatusCount
	if err := database.DB.Model(&models.Node{}).
		Select("status, COUNT(*) AS count").
		Where("cluster_id = ?", cluster.ID).
		Group("status").
		Order("status ASC").
		Scan(&statusCounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster status counts failed"})
		return
	}

	var roleCounts []ClusterRoleCount
	if err := database.DB.Model(&models.Node{}).
		Select("role, COUNT(*) AS count").
		Where("cluster_id = ?", cluster.ID).
		Group("role").
		Order("count DESC").
		Scan(&roleCounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster role counts failed"})
		return
	}

	c.JSON(http.StatusOK, ClusterDetailResponse{
		Cluster:      cluster,
		Capacity:     capacity,
		StatusCounts: statusCounts,
		RoleCounts:   roleCounts,
	})
}

func GetClusterStatusSummary(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var summary ClusterStatusSummary
	if ok, err := cache.GetJSON(c.Request.Context(), cache.ClusterSummaryKey(cluster.ID), &summary); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster status cache failed"})
		return
	} else if ok {
		if summary.Source == "" {
			summary.Source = "redis"
		}
		c.JSON(http.StatusOK, summary)
		return
	}

	var statusCounts []ClusterStatusCount
	if err := database.DB.Model(&models.Node{}).
		Select("status, COUNT(*) AS count").
		Where("cluster_id = ?", cluster.ID).
		Group("status").
		Order("status ASC").
		Scan(&statusCounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster status summary failed"})
		return
	}

	c.JSON(http.StatusOK, ClusterStatusSummary{
		ClusterID:    cluster.ID,
		Source:       "database",
		StatusCounts: statusCounts,
		Metrics:      models.JSONB{},
	})
}

func ListClusterNodes(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.Node{}).Preload("Cluster").Where("cluster_id = ?", c.Param("id"))

	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if role := strings.TrimSpace(c.Query("role")); role != "" {
		query = query.Where("role = ?", role)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("hostname ILIKE ? OR management_ip ILIKE ? OR service_ip ILIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count cluster nodes failed"})
		return
	}

	var nodes []models.Node
	if err := query.Order(nodeOrder(c, false)).Limit(pageSize).Offset((page - 1) * pageSize).Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list cluster nodes failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": nodes, "total": total, "page": page, "page_size": pageSize})
}

func CreateCluster(c *gin.Context) {
	var req ClusterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	cluster := clusterFromRequest(req)
	if err := database.DB.Create(&cluster).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create cluster failed"})
		return
	}

	c.JSON(http.StatusCreated, cluster)
}

func UpdateCluster(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var req ClusterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	updated := clusterFromRequest(req)
	updated.ID = cluster.ID
	updated.CreatedAt = cluster.CreatedAt
	if err := database.DB.Save(&updated).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update cluster failed"})
		return
	}

	c.JSON(http.StatusOK, updated)
}

func DeleteCluster(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var nodeCount int64
	if err := database.DB.Model(&models.Node{}).Where("cluster_id = ?", cluster.ID).Count(&nodeCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count cluster nodes failed"})
		return
	}
	if nodeCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster has nodes"})
		return
	}

	if err := database.DB.Delete(&cluster).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete cluster failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func ListNodes(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.Node{}).Preload("Cluster").Joins("LEFT JOIN clusters ON clusters.id = nodes.cluster_id")

	if clusterID := strings.TrimSpace(c.Query("cluster_id")); clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if role := strings.TrimSpace(c.Query("role")); role != "" {
		query = query.Where("role = ?", role)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("hostname ILIKE ? OR management_ip ILIKE ? OR service_ip ILIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count nodes failed"})
		return
	}

	var nodes []models.Node
	if err := query.Order(nodeOrder(c, true)).Limit(pageSize).Offset((page - 1) * pageSize).Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list nodes failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": nodes, "total": total, "page": page, "page_size": pageSize})
}

func GetNode(c *gin.Context) {
	var node models.Node
	if err := database.DB.Preload("Cluster").Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	c.JSON(http.StatusOK, node)
}

func GetNodeStatus(c *gin.Context) {
	var node models.Node
	if err := database.DB.Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	var snapshot NodeStatusSnapshot
	if ok, err := cache.GetJSON(c.Request.Context(), cache.NodeStatusKey(node.ID), &snapshot); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node status cache failed"})
		return
	} else if ok {
		if snapshot.Source == "" {
			snapshot.Source = "redis"
		}
		c.JSON(http.StatusOK, snapshot)
		return
	}

	c.JSON(http.StatusOK, NodeStatusSnapshot{
		NodeID:     node.ID,
		ClusterID:  node.ClusterID,
		Hostname:   node.Hostname,
		Status:     defaultString(node.Status, "unknown"),
		Source:     "database",
		ObservedAt: node.LastObservedAt,
		Metrics:    models.JSONB{},
	})
}

func CreateNode(c *gin.Context) {
	var req NodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if !clusterExists(req.ClusterID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster not found"})
		return
	}

	node := nodeFromRequest(req)
	if err := database.DB.Create(&node).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create node failed"})
		return
	}

	c.JSON(http.StatusCreated, node)
}

func UpdateNode(c *gin.Context) {
	var node models.Node
	if err := database.DB.Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	var req NodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if !clusterExists(req.ClusterID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster not found"})
		return
	}

	updated := nodeFromRequest(req)
	updated.ID = node.ID
	updated.CreatedAt = node.CreatedAt
	if err := database.DB.Save(&updated).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update node failed"})
		return
	}

	c.JSON(http.StatusOK, updated)
}

func DeleteNode(c *gin.Context) {
	var node models.Node
	if err := database.DB.Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	if err := database.DB.Delete(&node).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete node failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func clusterFromRequest(req ClusterRequest) models.Cluster {
	return models.Cluster{
		Name:           strings.TrimSpace(req.Name),
		Code:           strings.TrimSpace(req.Code),
		Type:           defaultString(req.Type, "hpc"),
		Environment:    defaultString(req.Environment, "prod"),
		Status:         defaultString(req.Status, "active"),
		Endpoint:       strings.TrimSpace(req.Endpoint),
		DataSourceType: strings.TrimSpace(req.DataSourceType),
		Description:    strings.TrimSpace(req.Description),
		Labels:         ensureJSONB(req.Labels),
		Metadata:       ensureJSONB(req.Metadata),
	}
}

func nodeFromRequest(req NodeRequest) models.Node {
	return models.Node{
		ClusterID:    req.ClusterID,
		Hostname:     strings.TrimSpace(req.Hostname),
		ManagementIP: strings.TrimSpace(req.ManagementIP),
		ServiceIP:    strings.TrimSpace(req.ServiceIP),
		Role:         strings.TrimSpace(req.Role),
		Status:       defaultString(req.Status, "unknown"),
		CPUCoreCount: req.CPUCoreCount,
		MemoryGB:     req.MemoryGB,
		GPUCount:     req.GPUCount,
		OS:           strings.TrimSpace(req.OS),
		Kernel:       strings.TrimSpace(req.Kernel),
		Arch:         strings.TrimSpace(req.Arch),
		Description:  strings.TrimSpace(req.Description),
		Labels:       ensureJSONB(req.Labels),
		Metadata:     ensureJSONB(req.Metadata),
	}
}

func clusterExists(id uint) bool {
	var count int64
	err := database.DB.Model(&models.Cluster{}).Where("id = ?", id).Count(&count).Error
	return err == nil && count > 0
}

func nodeExists(id uint) bool {
	var count int64
	err := database.DB.Model(&models.Node{}).Where("id = ?", id).Count(&count).Error
	return err == nil && count > 0
}

func dataSourceExists(id uint) bool {
	var count int64
	err := database.DB.Model(&models.DataSource{}).Where("id = ?", id).Count(&count).Error
	return err == nil && count > 0
}

func ensureJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return models.JSONB{}
	}
	return value
}

func defaultString(value string, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func nodeOrder(c *gin.Context, allowClusterSort bool) string {
	direction := "ASC"
	if strings.EqualFold(c.Query("sort_order"), "desc") || strings.EqualFold(c.Query("sort_order"), "descending") {
		direction = "DESC"
	}

	switch strings.TrimSpace(c.Query("sort_by")) {
	case "hostname":
		return "nodes.hostname " + direction + ", nodes.id ASC"
	case "cluster":
		if allowClusterSort {
			return "clusters.name " + direction + ", nodes.hostname ASC, nodes.id ASC"
		}
	case "role":
		return "nodes.role " + direction + ", nodes.hostname ASC, nodes.id ASC"
	case "status":
		return "nodes.status " + direction + ", nodes.hostname ASC, nodes.id ASC"
	case "last_observed_at":
		return "nodes.last_observed_at " + direction + " NULLS LAST, nodes.hostname ASC, nodes.id ASC"
	}

	return "nodes.hostname ASC, nodes.id ASC"
}

func pagination(c *gin.Context) (int, int) {
	page := parsePositiveInt(c.Query("page"), 1)
	pageSize := parsePositiveInt(c.Query("page_size"), 20)
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}
