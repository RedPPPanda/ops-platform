package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

const analysisPanelErrorCacheTTL = 30 * time.Second

func ListAnalysisTemplates(c *gin.Context) {
	templates, err := loadAnalysisTemplates()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load analysis templates failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": templates, "total": len(templates)})
}

func GetAnalysisDashboard(c *gin.Context) {
	template, ok, err := findAnalysisTemplate(c.Param("key"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load analysis template failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "analysis template not found"})
		return
	}

	clusterID := parseAnalysisUint(c.Query("cluster_id"))
	if clusterID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster_id is required"})
		return
	}
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", clusterID).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	analysisRange := defaultString(c.Query("range"), template.DefaultRange)
	to := time.Now()
	from := to.Add(-analysisRangeDuration(analysisRange))
	if strings.TrimSpace(analysisRange) == "all" {
		from = time.Date(2000, 1, 1, 0, 0, 0, 0, time.Local)
	}
	customTimeRange := false
	if parsed, ok := parseAnalysisTime(c.Query("to")); ok {
		to = parsed
		customTimeRange = true
	}
	if parsed, ok := parseAnalysisTime(c.Query("from")); ok {
		from = parsed
		customTimeRange = true
	}
	if !from.Before(to) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid analysis time range"})
		return
	}

	cacheRange := analysisRange
	if customTimeRange {
		cacheRange = analysisRange + ":" + strconv.FormatInt(from.Unix(), 10) + ":" + strconv.FormatInt(to.Unix(), 10)
	}
	cacheKey := cache.AnalysisDashboardKey(template.Key, cluster.ID, cacheRange, analysisTemplateSignature(template))
	if template.Cache.Enabled {
		var cached AnalysisDashboardResponse
		if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "load analysis cache failed"})
			return
		} else if ok && !analysisDashboardHasPanelErrors(cached) {
			cached.CacheKey = cacheKey
			cached.CacheHit = true
			maybeRefreshAnalysisDashboardAhead(c.Request.Context(), template, cluster.ID, analysisRange, from, to, cacheKey, false, customTimeRange)
			c.JSON(http.StatusOK, cached)
			return
		}
	}

	response := buildAnalysisDashboardResponse(c.Request.Context(), template, cluster.ID, analysisRange, from, to, cacheKey)
	if template.Cache.Enabled {
		cachedAt := time.Now()
		response.CachedAt = &cachedAt
		ttl := analysisCacheTTL(template, analysisRange)
		hasPanelErrors := analysisDashboardHasPanelErrors(response)
		if hasPanelErrors {
			ttl = analysisPanelErrorCacheTTL
		}
		if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache analysis dashboard failed"})
			return
		}
		if !hasPanelErrors {
			maybeRefreshAnalysisDashboardAhead(c.Request.Context(), template, cluster.ID, analysisRange, from, to, cacheKey, true, customTimeRange)
		}
	}
	c.JSON(http.StatusOK, response)
}

func analysisDashboardHasPanelErrors(response AnalysisDashboardResponse) bool {
	for _, panel := range response.Panels {
		if strings.EqualFold(strings.TrimSpace(panel.Status), "error") {
			return true
		}
	}
	return false
}

func buildAnalysisDashboardResponse(ctx context.Context, template AnalysisTemplate, clusterID uint, analysisRange string, from time.Time, to time.Time, cacheKey string) AnalysisDashboardResponse {
	response := AnalysisDashboardResponse{
		TemplateKey: template.Key,
		Title:       template.Title,
		Description: template.Description,
		ClusterID:   clusterID,
		Range:       analysisRange,
		From:        from,
		To:          to,
		CacheKey:    cacheKey,
		Panels:      make([]AnalysisPanelResult, 0, len(template.Panels)),
	}
	if len(template.Panels) == 0 {
		return response
	}
	response.Panels = make([]AnalysisPanelResult, len(template.Panels))
	parallelism := len(template.Panels)
	if parallelism > 4 {
		parallelism = 4
	}
	sem := make(chan struct{}, parallelism)
	var wg sync.WaitGroup
	for index, panel := range template.Panels {
		wg.Add(1)
		go func(index int, panel AnalysisPanelConfig) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			response.Panels[index] = runAnalysisPanelQuery(ctx, panel, clusterID, analysisRange, from, to)
		}(index, panel)
	}
	wg.Wait()
	return response
}

func parseAnalysisUint(value string) uint {
	parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0
	}
	return uint(parsed)
}

func analysisCacheTTL(template AnalysisTemplate, analysisRange string) time.Duration {
	seconds := template.Cache.RangeTTLSeconds[analysisRange]
	if seconds <= 0 {
		seconds = template.Cache.TTLSeconds
	}
	if seconds <= 0 {
		seconds = 3600
	}
	return time.Duration(seconds) * time.Second
}

func analysisRefreshAhead(template AnalysisTemplate, analysisRange string) time.Duration {
	seconds := template.Cache.RangeRefreshAheadSeconds[analysisRange]
	if seconds <= 0 {
		seconds = template.Cache.RefreshAheadSeconds
	}
	if seconds <= 0 {
		seconds = int(analysisCacheTTL(template, analysisRange).Seconds()) / 5
	}
	if seconds <= 0 {
		seconds = 60
	}
	return time.Duration(seconds) * time.Second
}

func maybeRefreshAnalysisDashboardAhead(ctx context.Context, template AnalysisTemplate, clusterID uint, analysisRange string, from time.Time, to time.Time, cacheKey string, cacheMiss bool, fixedTimeRange bool) {
	if !template.Cache.Enabled {
		return
	}
	lead := analysisRefreshAhead(template, analysisRange)
	if !cacheMiss {
		ttl, ok, err := cache.TTL(ctx, cacheKey)
		if err != nil || !ok || ttl > lead {
			return
		}
	}
	lockKey := cache.RefreshAheadLockKey(cacheKey)
	lockTTL := analysisCacheTTL(template, analysisRange) + 2*time.Minute
	if !cache.TryLock(ctx, lockKey, lockTTL) {
		return
	}
	delay := analysisCacheTTL(template, analysisRange) - lead
	if cacheMiss || delay < 0 {
		delay = 0
	}
	time.AfterFunc(delay, func() {
		refreshCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		defer cache.Delete(refreshCtx, lockKey)
		if !fixedTimeRange {
			to = time.Now()
			from = to.Add(-analysisRangeDuration(analysisRange))
		}
		response := buildAnalysisDashboardResponse(refreshCtx, template, clusterID, analysisRange, from, to, cacheKey)
		cachedAt := time.Now()
		response.CachedAt = &cachedAt
		_ = cache.SetJSON(refreshCtx, cacheKey, response, analysisCacheTTL(template, analysisRange))
	})
}

func analysisRangeDuration(value string) time.Duration {
	switch strings.TrimSpace(value) {
	case "1h":
		return time.Hour
	case "6h":
		return 6 * time.Hour
	case "24h":
		return 24 * time.Hour
	case "7d":
		return 7 * 24 * time.Hour
	case "30d":
		return 30 * 24 * time.Hour
	case "90d", "3m":
		return 90 * 24 * time.Hour
	case "180d", "6m":
		return 180 * 24 * time.Hour
	case "365d", "1y":
		return 365 * 24 * time.Hour
	case "all":
		return 3650 * 24 * time.Hour
	default:
		return 7 * 24 * time.Hour
	}
}

func parseAnalysisTime(value string) (time.Time, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, true
	}
	return time.Time{}, false
}
