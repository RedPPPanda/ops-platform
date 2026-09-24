package api

import (
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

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

	var capacityNodes []models.Node
	if err := database.DB.Select("role, cpu_core_count, memory_gb, gpu_count").Where("cluster_id = ?", cluster.ID).Find(&capacityNodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster capacity breakdown failed"})
		return
	}
	capacityBreakdown := clusterCapacityBreakdown(capacityNodes)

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
		Cluster:           cluster,
		Capacity:          capacity,
		CapacityBreakdown: capacityBreakdown,
		StatusCounts:      statusCounts,
		RoleCounts:        roleCounts,
	})
}

func clusterCapacityBreakdown(nodes []models.Node) ClusterCapacityBreakdown {
	breakdown := ClusterCapacityBreakdown{Roles: map[string]ClusterCapacity{}}
	for _, node := range nodes {
		role := strings.ToLower(strings.TrimSpace(node.Role))
		if role == "" {
			role = "unknown"
		}
		item := breakdown.Roles[role]
		item.NodeCount++
		item.CPUCore += int64(node.CPUCoreCount)
		item.MemoryGB += int64(node.MemoryGB)
		item.GPUCount += int64(node.GPUCount)
		breakdown.Roles[role] = item

		if infrastructureNodeRole(role) {
			breakdown.Infrastructure.NodeCount++
			breakdown.Infrastructure.CPUCore += int64(node.CPUCoreCount)
			breakdown.Infrastructure.MemoryGB += int64(node.MemoryGB)
			breakdown.Infrastructure.GPUCount += int64(node.GPUCount)
			continue
		}
		breakdown.Compute.NodeCount++
		breakdown.Compute.CPUCore += int64(node.CPUCoreCount)
		breakdown.Compute.MemoryGB += int64(node.MemoryGB)
		breakdown.Compute.GPUCount += int64(node.GPUCount)
	}
	return breakdown
}

func infrastructureNodeRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "service", "infrastructure", "management", "login", "storage":
		return true
	default:
		return false
	}
}

func ListClusterNodes(c *gin.Context) {
	page, pageSize := pagination(c)
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	query := database.DB.Model(&models.Node{}).Preload("Cluster").Where("cluster_id = ?", c.Param("id"))

	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("hostname ILIKE ? OR management_ip ILIKE ? OR service_ip ILIKE ?", like, like, like)
	}

	var nodes []models.Node
	if err := query.Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list cluster nodes failed"})
		return
	}

	liveNodes := nodeStatusesFromDatabase(nodes)
	nodes = filterClusterNodesByMonitoringAccess(nodes, liveNodes, c.Query("monitoring"))
	nodes = filterLiveClusterNodes(nodes, c.Query("status"))
	roleCounts := roleCountsFromNodes(nodes)
	nodes = filterClusterNodesByRole(nodes, c.Query("role"))
	slurmStates := map[string]string{}
	sortBy := strings.TrimSpace(c.Query("sort_by"))
	if strings.TrimSpace(c.Query("slurm_state")) != "" || sortBy == "slurm_state" || sortBy == "health" {
		slurmStates = clusterNodeSlurmStatesFromDatabase(cluster.ID, nodes)
		nodes = filterClusterNodesBySlurmState(nodes, slurmStates, c.Query("slurm_state"))
	}
	sortClusterNodes(nodes, c, slurmStates)
	total := int64(len(nodes))
	start := (page - 1) * pageSize
	if start > len(nodes) {
		start = len(nodes)
	}
	end := start + pageSize
	if end > len(nodes) {
		end = len(nodes)
	}

	c.JSON(http.StatusOK, gin.H{"items": nodes[start:end], "total": total, "page": page, "page_size": pageSize, "role_counts": roleCounts})
}

func nodeStatusesFromDatabase(nodes []models.Node) map[string]observedNodeStatus {
	result := make(map[string]observedNodeStatus, len(nodes))
	for _, node := range nodes {
		if node.LastObservedAt == nil {
			continue
		}
		result[node.Hostname] = observedNodeStatus{Status: defaultString(node.Status, "unknown"), ObservedAt: node.LastObservedAt}
	}
	return result
}

func filterClusterNodesByMonitoringAccess(nodes []models.Node, liveNodes map[string]observedNodeStatus, mode string) []models.Node {
	mode = strings.TrimSpace(mode)
	if mode == "" || mode == "all" {
		return nodes
	}
	liveByLowerHostname := liveNodeStatusesByLowerHostname(liveNodes)
	filtered := make([]models.Node, 0, len(nodes))
	for _, node := range nodes {
		_, monitored := liveNodes[node.Hostname]
		if !monitored {
			_, monitored = liveByLowerHostname[strings.ToLower(node.Hostname)]
		}
		if (mode == "monitored" && monitored) || (mode == "unmonitored" && !monitored) {
			filtered = append(filtered, node)
		}
	}
	return filtered
}

func filterClusterNodesByRole(nodes []models.Node, role string) []models.Node {
	role = strings.TrimSpace(role)
	if role == "" {
		return nodes
	}
	filtered := make([]models.Node, 0, len(nodes))
	for _, node := range nodes {
		if strings.EqualFold(node.Role, role) {
			filtered = append(filtered, node)
		}
	}
	return filtered
}

func roleCountsFromNodes(nodes []models.Node) []ClusterRoleCount {
	counts := map[string]int64{}
	for _, node := range nodes {
		counts[defaultString(node.Role, "unknown")]++
	}
	roles := make([]ClusterRoleCount, 0, len(counts))
	for role, count := range counts {
		roles = append(roles, ClusterRoleCount{Role: role, Count: count})
	}
	sort.SliceStable(roles, func(i, j int) bool {
		if roles[i].Count == roles[j].Count {
			return roles[i].Role < roles[j].Role
		}
		return roles[i].Count > roles[j].Count
	})
	return roles
}

func liveNodeStatusesByLowerHostname(liveNodes map[string]observedNodeStatus) map[string]observedNodeStatus {
	liveByLowerHostname := make(map[string]observedNodeStatus, len(liveNodes))
	for hostname, live := range liveNodes {
		liveByLowerHostname[strings.ToLower(hostname)] = live
	}
	return liveByLowerHostname
}

func filterLiveClusterNodes(nodes []models.Node, status string) []models.Node {
	status = strings.TrimSpace(status)
	if status == "" {
		return nodes
	}
	filtered := make([]models.Node, 0, len(nodes))
	for _, node := range nodes {
		if strings.EqualFold(node.Status, status) {
			filtered = append(filtered, node)
		}
	}
	return filtered
}

func sortClusterNodes(nodes []models.Node, c *gin.Context, slurmStates map[string]string) {
	desc := strings.EqualFold(c.Query("sort_order"), "desc") || strings.EqualFold(c.Query("sort_order"), "descending")
	sortBy := strings.TrimSpace(c.Query("sort_by"))
	sort.SliceStable(nodes, func(i, j int) bool {
		left, right := nodes[i], nodes[j]
		compare := 0
		switch sortBy {
		case "role":
			compare = strings.Compare(left.Role, right.Role)
		case "status":
			compare = strings.Compare(left.Status, right.Status)
		case "last_observed_at":
			compare = compareNodeObservedAt(left.LastObservedAt, right.LastObservedAt)
		case "slurm_state":
			compare = slurmStateSortRank(slurmStates[left.Hostname]) - slurmStateSortRank(slurmStates[right.Hostname])
			if compare == 0 {
				compare = strings.Compare(slurmStates[left.Hostname], slurmStates[right.Hostname])
			}
		case "health":
			compare = nodeHealthSortRank(left.Status, slurmStates[left.Hostname]) - nodeHealthSortRank(right.Status, slurmStates[right.Hostname])
		default:
			compare = strings.Compare(left.Hostname, right.Hostname)
		}
		if compare == 0 {
			compare = strings.Compare(left.Hostname, right.Hostname)
		}
		if desc {
			return compare > 0
		}
		return compare < 0
	})
}

func nodeHealthSortRank(nodeStatus, slurmState string) int {
	nodeRank := 1
	switch strings.ToLower(strings.TrimSpace(nodeStatus)) {
	case "offline":
		nodeRank = 0
	case "online":
		nodeRank = 2
	case "maintenance", "stale", "unknown", "":
		nodeRank = 1
	}
	slurmRank := slurmStateSortRank(slurmState)
	if slurmRank < nodeRank {
		return slurmRank
	}
	return nodeRank
}

func compareNodeObservedAt(left *time.Time, right *time.Time) int {
	if left == nil && right == nil {
		return 0
	}
	if left == nil {
		return 1
	}
	if right == nil {
		return -1
	}
	if left.Equal(*right) {
		return 0
	}
	if left.Before(*right) {
		return -1
	}
	return 1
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

	attempt := attemptClusterDelete(
		func() ([]ClusterDependency, error) {
			return collectClusterDependencies(database.DB, cluster.ID)
		},
		func() error {
			return database.DB.Delete(&cluster).Error
		},
	)
	if attempt.dependencyErr != nil {
		log.Printf("cluster dependency check failed cluster_id=%d: %v", cluster.ID, attempt.dependencyErr)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check cluster dependencies failed"})
		return
	}
	if len(attempt.dependencies) > 0 {
		c.JSON(http.StatusConflict, clusterDeleteConflictBody(attempt.dependencies))
		return
	}

	if attempt.deleteErr != nil {
		if isForeignKeyViolation(attempt.deleteErr) {
			log.Printf("cluster deletion blocked by foreign key cluster_id=%d: %v", cluster.ID, attempt.deleteErr)
			dependencies, dependencyErr := collectClusterDependencies(database.DB, cluster.ID)
			if dependencyErr == nil {
				c.JSON(http.StatusConflict, clusterDeleteConflictBody(dependencies))
				return
			}
			log.Printf("cluster dependency recheck failed cluster_id=%d: %v", cluster.ID, dependencyErr)
			c.JSON(http.StatusConflict, clusterDeleteConflictBody(nil))
			return
		}
		log.Printf("delete cluster failed cluster_id=%d: %v", cluster.ID, attempt.deleteErr)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete cluster failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
