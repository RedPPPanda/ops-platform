package api

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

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

func importNodeRows(rows [][]string) NodeImportReport {
	report := NodeImportReport{Errors: []string{}}
	if len(rows) == 0 {
		return report
	}

	header := map[string]int{}
	for index, name := range rows[0] {
		header[strings.TrimSpace(name)] = index
	}
	required := []string{"cluster_code", "hostname"}
	for _, name := range required {
		if _, ok := header[name]; !ok {
			report.Errors = append(report.Errors, fmt.Sprintf("missing column %s", name))
			return report
		}
	}

	for rowIndex, row := range rows[1:] {
		line := rowIndex + 2
		clusterCode := csvValue(row, header, "cluster_code")
		hostname := csvValue(row, header, "hostname")
		if clusterCode == "" || hostname == "" {
			report.Skipped++
			report.Errors = append(report.Errors, fmt.Sprintf("line %d: cluster_code and hostname are required", line))
			continue
		}

		var cluster models.Cluster
		if err := database.DB.Where("code = ?", clusterCode).First(&cluster).Error; err != nil {
			report.Skipped++
			report.Errors = append(report.Errors, fmt.Sprintf("line %d: cluster %s not found", line, clusterCode))
			continue
		}

		var node models.Node
		err := database.DB.Where("cluster_id = ? AND hostname = ?", cluster.ID, hostname).First(&node).Error
		isCreate := errors.Is(err, gorm.ErrRecordNotFound)
		if err != nil && !isCreate {
			report.Skipped++
			report.Errors = append(report.Errors, fmt.Sprintf("line %d: load node failed", line))
			continue
		}

		node.ClusterID = cluster.ID
		node.Hostname = hostname
		node.ManagementIP = csvValue(row, header, "management_ip")
		node.ServiceIP = csvValue(row, header, "service_ip")
		node.Role = csvValue(row, header, "role")
		node.Status = defaultString(csvValue(row, header, "status"), "unknown")
		node.CPUCoreCount = csvInt(row, header, "cpu_core_count")
		node.MemoryGB = csvInt(row, header, "memory_gb")
		node.GPUCount = csvInt(row, header, "gpu_count")
		node.OS = csvValue(row, header, "os")
		node.Kernel = csvValue(row, header, "kernel")
		node.Arch = csvValue(row, header, "arch")
		node.Description = csvValue(row, header, "description")
		node.Labels = ensureJSONB(node.Labels)
		node.Metadata = ensureJSONB(node.Metadata)

		if err := database.DB.Save(&node).Error; err != nil {
			report.Skipped++
			report.Errors = append(report.Errors, fmt.Sprintf("line %d: save node failed", line))
			continue
		}
		if isCreate {
			report.Created++
		} else {
			report.Updated++
		}
	}

	return report
}

func csvValue(row []string, header map[string]int, name string) string {
	index, ok := header[name]
	if !ok || index >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[index])
}

func csvInt(row []string, header map[string]int, name string) int {
	value := csvValue(row, header, name)
	if value == "" {
		return 0
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return parsed
}
