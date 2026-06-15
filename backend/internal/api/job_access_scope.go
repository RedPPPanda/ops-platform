package api

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

const jobReadSelfPermission = "job_read_self"

type jobAccessScope struct {
	Username string
	SelfOnly bool
}

func resolveJobAccessScope(c *gin.Context, fullPermission string) (jobAccessScope, bool) {
	if requestHasPermission(c, fullPermission) {
		return jobAccessScope{Username: strings.TrimSpace(c.Query("user"))}, true
	}
	if !requestHasPermission(c, jobReadSelfPermission) {
		c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
		return jobAccessScope{}, false
	}

	username := strings.TrimSpace(currentUsername(c))
	if username == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing current user"})
		return jobAccessScope{}, false
	}
	return jobAccessScope{Username: username, SelfOnly: true}, true
}

func enforceJobAccessScope(c *gin.Context, fullPermission string, requestedUser string) (string, bool) {
	scope, ok := resolveJobAccessScope(c, fullPermission)
	if !ok {
		return "", false
	}
	if scope.SelfOnly {
		return scope.Username, true
	}
	return strings.TrimSpace(requestedUser), true
}

func requireJobOwnershipForScope(c *gin.Context, scope jobAccessScope, clusterID uint, jobID string) bool {
	if !scope.SelfOnly {
		return true
	}
	if strings.TrimSpace(jobID) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "job_id is required for self scoped request"})
		return false
	}
	if jobArchiveJobOwnedByUser(clusterID, jobID, scope.Username) {
		return true
	}
	c.JSON(http.StatusForbidden, gin.H{"error": "job does not belong to current user"})
	return false
}

func jobArchiveJobOwnedByUser(clusterID uint, jobID string, username string) bool {
	jobID = strings.TrimSpace(jobID)
	username = strings.TrimSpace(username)
	if clusterID == 0 || jobID == "" || username == "" {
		return false
	}

	var count int64
	if err := database.DB.Model(&models.JobCurrent{}).
		Where("cluster_id = ? AND job_id = ? AND \"user\" = ?", clusterID, jobID, username).
		Limit(1).
		Count(&count).Error; err == nil && count > 0 {
		return true
	}
	if err := database.DB.Model(&models.JobHistory{}).
		Where("cluster_id = ? AND job_id = ? AND \"user\" = ?", clusterID, jobID, username).
		Limit(1).
		Count(&count).Error; err == nil && count > 0 {
		return true
	}
	if err := database.DB.Model(&models.JobHistorySample{}).
		Where("cluster_id = ? AND job_id = ? AND \"user\" = ?", clusterID, jobID, username).
		Limit(1).
		Count(&count).Error; err == nil && count > 0 {
		return true
	}
	if err := database.DB.Model(&models.JobNodeHistorySample{}).
		Where("cluster_id = ? AND job_id = ? AND \"user\" = ?", clusterID, jobID, username).
		Limit(1).
		Count(&count).Error; err == nil && count > 0 {
		return true
	}
	return false
}
