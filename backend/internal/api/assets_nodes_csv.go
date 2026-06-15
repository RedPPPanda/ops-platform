package api

import (
	"encoding/csv"
	"net/http"
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func ExportNodes(c *gin.Context) {
	query := database.DB.Model(&models.Node{}).Preload("Cluster").Joins("LEFT JOIN clusters ON clusters.id = nodes.cluster_id")
	if clusterID := strings.TrimSpace(c.Query("cluster_id")); clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("nodes.status = ?", status)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("hostname ILIKE ? OR management_ip ILIKE ? OR service_ip ILIKE ?", like, like, like)
	}

	var nodes []models.Node
	if err := query.Order(nodeOrder(c, true)).Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "export nodes failed"})
		return
	}

	c.Header("Content-Disposition", `attachment; filename="nodes.csv"`)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	writer := csv.NewWriter(c.Writer)
	_ = writer.Write([]string{"cluster_code", "hostname", "management_ip", "service_ip", "role", "status", "cpu_core_count", "memory_gb", "gpu_count", "os", "kernel", "arch", "description"})
	for _, node := range nodes {
		_ = writer.Write([]string{
			node.Cluster.Code,
			node.Hostname,
			node.ManagementIP,
			node.ServiceIP,
			node.Role,
			node.Status,
			strconv.Itoa(node.CPUCoreCount),
			strconv.Itoa(node.MemoryGB),
			strconv.Itoa(node.GPUCount),
			node.OS,
			node.Kernel,
			node.Arch,
			node.Description,
		})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		c.Status(http.StatusInternalServerError)
	}
}

func ImportNodes(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file is required"})
		return
	}
	handle, err := file.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "open file failed"})
		return
	}
	defer handle.Close()

	reader := csv.NewReader(handle)
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid csv"})
		return
	}
	report := importNodeRows(rows)
	c.JSON(http.StatusOK, report)
}
