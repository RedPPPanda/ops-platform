package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type UserLoginAuditSummary struct {
	KnownUsers      int64      `json:"known_users"`
	OnlineUsers     int64      `json:"online_users"`
	RecentUsers     int64      `json:"recent_users"`
	InactiveUsers   int64      `json:"inactive_users"`
	NoRecordUsers   int64      `json:"no_record_users"`
	CurrentSessions int64      `json:"current_sessions"`
	SessionRows     int64      `json:"session_rows"`
	ZombieProcesses int64      `json:"zombie_processes_total"`
	ObservedAt      *time.Time `json:"observed_at,omitempty"`
	Source          string     `json:"source"`
	CacheHit        bool       `json:"cache_hit"`
}

type UserLoginStatusCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type UserLoginAuditDiagnostic struct {
	ClusterID       uint                      `json:"cluster_id"`
	ClusterName     string                    `json:"cluster_name"`
	ClusterCode     string                    `json:"cluster_code"`
	KnownUsers      int64                     `json:"known_users"`
	CurrentSessions int64                     `json:"current_sessions"`
	StatusCounts    map[string]int64          `json:"status_counts"`
	LoginNodes      []UserLoginNodeDiagnostic `json:"login_nodes"`
	DuplicateScrape bool                      `json:"duplicate_scrape"`
	LastObservedAt  *time.Time                `json:"last_observed_at,omitempty"`
	Messages        []string                  `json:"messages"`
}

type UserLoginNodeDiagnostic struct {
	Instance       string     `json:"instance"`
	SessionRows    int        `json:"session_rows"`
	UserCount      int        `json:"user_count"`
	Jobs           []string   `json:"jobs"`
	LastObservedAt *time.Time `json:"last_observed_at,omitempty"`
}

func ListUserLoginSnapshots(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.UserLoginSnapshot{}).Preload("Cluster")
	query = applyUserLoginSnapshotFilters(query, c)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count user login snapshots failed"})
		return
	}

	var items []models.UserLoginSnapshot
	sortBy := userLoginSnapshotSort(c.Query("sort_by"))
	sortOrder := userLoginSortOrder(c.Query("sort_order"))
	if err := query.Order(sortBy + " " + sortOrder).Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list user login snapshots failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func GetUserLoginSummary(c *gin.Context) {
	clusterID := parseOptionalUint(c.Query("cluster_id"))
	if clusterID != nil {
		cacheKey := cache.UserLoginAuditKey(*clusterID)
		var cached struct {
			Summary map[string]any `json:"summary"`
		}
		if ok, _ := cache.GetJSON(c.Request.Context(), cacheKey, &cached); ok && cached.Summary != nil {
			c.JSON(http.StatusOK, cachedUserLoginSummary(cached.Summary))
			return
		}
	}

	var summary UserLoginAuditSummary
	query := database.DB.Model(&models.UserLoginSnapshot{})
	if clusterID != nil {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	if err := query.Count(&summary.KnownUsers).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count user login snapshots failed"})
		return
	}
	var counts []UserLoginStatusCount
	if err := query.Select("status, COUNT(*) AS count").Group("status").Scan(&counts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count user login status failed"})
		return
	}
	for _, count := range counts {
		switch count.Status {
		case "online":
			summary.OnlineUsers = count.Count
		case "recent":
			summary.RecentUsers = count.Count
		case "inactive":
			summary.InactiveUsers = count.Count
		case "no_record":
			summary.NoRecordUsers = count.Count
		}
	}
	sessionQuery := database.DB.Model(&models.UserLoginSession{})
	if clusterID != nil {
		sessionQuery = sessionQuery.Where("cluster_id = ?", *clusterID)
	}
	_ = sessionQuery.Count(&summary.SessionRows).Error
	_ = query.Select("COALESCE(SUM(current_sessions), 0)").Scan(&summary.CurrentSessions).Error
	var observedAt time.Time
	if err := query.Select("MAX(observed_at)").Scan(&observedAt).Error; err == nil && !observedAt.IsZero() {
		summary.ObservedAt = &observedAt
	}
	summary.Source = "database"
	c.JSON(http.StatusOK, summary)
}

func GetUserLoginDiagnostics(c *gin.Context) {
	var clusters []models.Cluster
	clusterQuery := database.DB.Model(&models.Cluster{})
	if clusterID := parseOptionalUint(c.Query("cluster_id")); clusterID != nil {
		clusterQuery = clusterQuery.Where("id = ?", *clusterID)
	}
	if err := clusterQuery.Order("id ASC").Find(&clusters).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list clusters failed"})
		return
	}

	items := make([]UserLoginAuditDiagnostic, 0, len(clusters))
	for _, cluster := range clusters {
		item := buildUserLoginDiagnostic(cluster)
		if item.KnownUsers == 0 && item.CurrentSessions == 0 && len(item.LoginNodes) == 0 {
			continue
		}
		items = append(items, item)
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func ListUserLoginSessions(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.UserLoginSession{}).Preload("Cluster")
	if clusterID := parseOptionalUint(c.Query("cluster_id")); clusterID != nil {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	if username := strings.TrimSpace(c.Query("user")); username != "" {
		query = query.Where("username = ?", username)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("username ILIKE ? OR instance ILIKE ? OR source ILIKE ? OR tty ILIKE ?", like, like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count user login sessions failed"})
		return
	}
	var items []models.UserLoginSession
	if err := query.Order("start_at DESC NULLS LAST, username ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list user login sessions failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func buildUserLoginDiagnostic(cluster models.Cluster) UserLoginAuditDiagnostic {
	item := UserLoginAuditDiagnostic{
		ClusterID:    cluster.ID,
		ClusterName:  cluster.Name,
		ClusterCode:  cluster.Code,
		StatusCounts: map[string]int64{},
		LoginNodes:   []UserLoginNodeDiagnostic{},
		Messages:     []string{},
	}
	var counts []UserLoginStatusCount
	_ = database.DB.Model(&models.UserLoginSnapshot{}).
		Where("cluster_id = ?", cluster.ID).
		Select("status, COUNT(*) AS count").
		Group("status").
		Scan(&counts).Error
	for _, count := range counts {
		item.StatusCounts[count.Status] = count.Count
		item.KnownUsers += count.Count
	}
	_ = database.DB.Model(&models.UserLoginSnapshot{}).
		Where("cluster_id = ?", cluster.ID).
		Select("COALESCE(SUM(current_sessions), 0)").
		Scan(&item.CurrentSessions).Error
	var snapshotObserved time.Time
	_ = database.DB.Model(&models.UserLoginSnapshot{}).
		Where("cluster_id = ?", cluster.ID).
		Select("MAX(observed_at)").
		Scan(&snapshotObserved).Error
	if !snapshotObserved.IsZero() {
		item.LastObservedAt = &snapshotObserved
	}

	var sessions []models.UserLoginSession
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&sessions).Error
	nodes := map[string]*UserLoginNodeDiagnostic{}
	nodeUsers := map[string]map[string]bool{}
	nodeJobs := map[string]map[string]bool{}
	for _, session := range sessions {
		instance := strings.TrimSpace(session.Instance)
		if instance == "" {
			instance = "unknown"
		}
		node, ok := nodes[instance]
		if !ok {
			node = &UserLoginNodeDiagnostic{Instance: instance}
			nodes[instance] = node
			nodeUsers[instance] = map[string]bool{}
			nodeJobs[instance] = map[string]bool{}
		}
		node.SessionRows++
		nodeUsers[instance][session.Username] = true
		for _, job := range strings.Split(jsonbString(session.Labels, "scrape_jobs"), ",") {
			if job = strings.TrimSpace(job); job != "" {
				nodeJobs[instance][job] = true
			}
		}
		if len(nodeJobs[instance]) == 0 {
			if job := strings.TrimSpace(jsonbString(session.Labels, "job")); job != "" {
				nodeJobs[instance][job] = true
			}
		}
		if node.LastObservedAt == nil || session.ObservedAt.After(*node.LastObservedAt) {
			observedAt := session.ObservedAt
			node.LastObservedAt = &observedAt
		}
	}
	for instance, node := range nodes {
		node.UserCount = len(nodeUsers[instance])
		node.Jobs = sortedStringMapKeys(nodeJobs[instance])
		if len(node.Jobs) > 1 {
			item.DuplicateScrape = true
		}
		item.LoginNodes = append(item.LoginNodes, *node)
	}
	sort.Slice(item.LoginNodes, func(i, j int) bool {
		return item.LoginNodes[i].Instance < item.LoginNodes[j].Instance
	})
	if item.KnownUsers == 0 {
		item.Messages = append(item.Messages, "还没有用户登录审计快照，请先运行 user_login_archive 调度任务。")
	}
	if len(item.LoginNodes) == 0 {
		item.Messages = append(item.Messages, "当前没有登录会话明细，可能是 login 节点无人登录或 session_info 指标未采集。")
	}
	if item.DuplicateScrape {
		item.Messages = append(item.Messages, "检测到同一登录节点存在多个 scrape job，归档任务已按 instance/user 去重汇总。")
	}
	if item.StatusCounts["no_record"] > 0 {
		item.Messages = append(item.Messages, "存在无登录记录用户，这通常表示用户只出现在 GPFS/作业数据中，未出现在当前 wtmp 历史窗口。")
	}
	return item
}

func applyUserLoginSnapshotFilters(query *gorm.DB, c *gin.Context) *gorm.DB {
	if clusterID := parseOptionalUint(c.Query("cluster_id")); clusterID != nil {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if username := strings.TrimSpace(c.Query("user")); username != "" {
		query = query.Where("username = ?", username)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("username ILIKE ? OR known_from ILIKE ? OR login_nodes ILIKE ?", like, like, like)
	}
	return query
}

func userLoginSnapshotSort(value string) string {
	switch strings.TrimSpace(value) {
	case "username":
		return "username"
	case "current_sessions":
		return "current_sessions"
	case "history_sessions":
		return "history_sessions"
	case "last_login_at":
		return "last_login_at"
	case "days_since_last_login":
		return "days_since_last_login"
	case "status":
		return "status"
	default:
		return "current_sessions"
	}
}

func userLoginSortOrder(value string) string {
	if strings.EqualFold(strings.TrimSpace(value), "asc") {
		return "ASC"
	}
	return "DESC"
}

func cachedUserLoginSummary(values map[string]any) UserLoginAuditSummary {
	summary := UserLoginAuditSummary{
		KnownUsers:      int64Number(values["known_users"]),
		OnlineUsers:     int64Number(values["online_users"]),
		RecentUsers:     int64Number(values["recent_users"]),
		InactiveUsers:   int64Number(values["inactive_users"]),
		NoRecordUsers:   int64Number(values["no_record_users"]),
		CurrentSessions: int64Number(values["session_total"]),
		SessionRows:     int64Number(values["session_rows"]),
		ZombieProcesses: int64Number(values["zombie_processes_total"]),
		Source:          "redis",
		CacheHit:        true,
	}
	if value, ok := values["observed_at"].(string); ok {
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			summary.ObservedAt = &parsed
		}
	}
	return summary
}

func int64Number(value any) int64 {
	switch typed := value.(type) {
	case int:
		return int64(typed)
	case int64:
		return typed
	case float64:
		return int64(typed)
	default:
		return 0
	}
}

func jsonbString(values models.JSONB, key string) string {
	if values == nil {
		return ""
	}
	value, ok := values[key]
	if !ok || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}

func sortedStringMapKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key, ok := range values {
		if ok && strings.TrimSpace(key) != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}
