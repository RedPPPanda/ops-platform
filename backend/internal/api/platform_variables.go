package api

import (
	"fmt"
	"log"
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func ListPlatformVariables(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		log.Printf("load platform variable config failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.PlatformVariable{}).Preload("DataSource").Preload("MetricTemplate").
		Where("definition_source = ?", platformVariableDefinitionSource)
	var err error
	query, err = applyPlatformVariableListFilters(c, query)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count platform variables failed"})
		return
	}
	var items []models.PlatformVariable
	if err := query.Order("priority ASC, id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list platform variables failed"})
		return
	}
	for index := range items {
		items[index].Editable = true
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func CreatePlatformVariable(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}
	var req PlatformVariableRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := platformVariableFromRequest(req, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.DefinitionSource = platformVariableDefinitionSource
	item.DefinitionKey = item.Key
	_, err = mutatePlatformVariableConfigPackage(func(items []PlatformVariableRequest) ([]PlatformVariableRequest, error) {
		for _, existing := range items {
			if strings.TrimSpace(existing.Key) == item.Key {
				return nil, fmt.Errorf("platform variable config key already exists")
			}
		}
		return append(items, platformVariableRequestFromModel(item)), nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write platform variable config failed"})
		return
	}
	_ = database.DB.Where("definition_source = ? AND definition_key = ?", platformVariableDefinitionSource, item.Key).First(&item).Error
	c.JSON(http.StatusCreated, item)
}

func UpdatePlatformVariable(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}
	var existing models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND id = ?", platformVariableDefinitionSource, c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "platform variable not found"})
		return
	}
	var req PlatformVariableRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := platformVariableFromRequest(req, &existing)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt
	item.DefinitionSource = platformVariableDefinitionSource
	oldDefinitionKey := existing.DefinitionKey
	if oldDefinitionKey == "" {
		oldDefinitionKey = existing.Key
	}
	item.DefinitionKey = item.Key
	_, err = mutatePlatformVariableConfigPackage(func(items []PlatformVariableRequest) ([]PlatformVariableRequest, error) {
		replaced := false
		next := make([]PlatformVariableRequest, 0, len(items))
		for _, existingItem := range items {
			if strings.TrimSpace(existingItem.Key) == oldDefinitionKey || strings.TrimSpace(existingItem.Key) == existing.Key {
				next = append(next, platformVariableRequestFromModel(item))
				replaced = true
				continue
			}
			next = append(next, existingItem)
		}
		if !replaced {
			next = append(next, platformVariableRequestFromModel(item))
		}
		return next, nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write platform variable config failed"})
		return
	}
	_ = database.DB.Where("definition_source = ? AND definition_key = ?", platformVariableDefinitionSource, item.Key).First(&item).Error
	c.JSON(http.StatusOK, item)
}

func DeletePlatformVariable(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}
	var item models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND id = ?", platformVariableDefinitionSource, c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "platform variable not found"})
		return
	}
	_, err := mutatePlatformVariableConfigPackage(func(items []PlatformVariableRequest) ([]PlatformVariableRequest, error) {
		next := make([]PlatformVariableRequest, 0, len(items))
		for _, existingItem := range items {
			if strings.TrimSpace(existingItem.Key) == item.DefinitionKey || strings.TrimSpace(existingItem.Key) == item.Key {
				continue
			}
			next = append(next, existingItem)
		}
		return next, nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write platform variable config failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func ListPlatformVariableReferences(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND id = ?", platformVariableDefinitionSource, c.Param("id")).First(&variable).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "platform variable not found"})
		return
	}
	references, err := platformVariableReferences(variable)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list platform variable references failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": references, "total": len(references)})
}

func PreviewPlatformVariable(c *gin.Context) {
	var req PlatformVariablePreviewRequest
	_ = c.ShouldBindJSON(&req)

	variable, err := previewVariableFromRequest(c, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	response, err := previewPlatformVariable(c.Request.Context(), variable, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, response)
}
