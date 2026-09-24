package api

import (
	"errors"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

func aggregatePrometheusNodesWithDiagnostics(config models.JSONB, results []PrometheusQueryResult, now time.Time, staleAfter time.Duration, offlineAfter time.Duration) (map[string]*discoveredNode, DataSourceDiscoverDiagnostics) {
	instanceLabel := metricLabelName(config, "instance", "instance")
	nodeLabel := nodeMetricLabelName(config)
	roleLabel := metricLabelName(config, "role", "role")
	jobLabel := metricLabelName(config, "job", "job")

	diagnostics := DataSourceDiscoverDiagnostics{
		PrometheusResultCount: int64(len(results)),
	}
	nodes := make(map[string]*discoveredNode)
	for _, result := range results {
		instance := strings.TrimSpace(result.Metric[instanceLabel])
		hostname := strings.TrimSpace(result.Metric[nodeLabel])
		if hostname == "" {
			hostname = hostnameFromInstance(instance)
		}
		if hostname == "" {
			diagnostics.DiscardedResultCount++
			continue
		}
		diagnostics.RecognizedNodeCount++

		node, ok := nodes[hostname]
		if !ok {
			node = &discoveredNode{
				Hostname:    hostname,
				Status:      "offline",
				ExporterSet: map[string]struct{}{},
				Jobs:        map[string]struct{}{},
				ObservedAt:  &now,
			}
			nodes[hostname] = node
		}

		role := strings.TrimSpace(result.Metric[roleLabel])
		node.Role = mergeDiscoveredNodeRole(node.Role, role)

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
		observedAt := prometheusSampleTimestamp(result)
		node.LastValue = value
		if observedAt != nil && (node.ObservedAt == nil || observedAt.After(*node.ObservedAt)) {
			node.ObservedAt = observedAt
		}
		node.Status = mergeObservedStatus(node.Status, observedTargetStatus(value, observedAt, now, staleAfter, offlineAfter))
	}

	return nodes, diagnostics
}

func nodeMetricLabelName(config models.JSONB) string {
	if value := metricLabelName(config, "node", ""); value != "" {
		return value
	}
	if value := metricLabelName(config, "hostname", ""); value != "" {
		return value
	}
	return "node"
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
		"instances":        uniqueStrings(item.Instances),
	}

	role := strings.TrimSpace(item.Role)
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

	// A discovery result without an explicit, usable role must not erase a role
	// assigned in the asset inventory (for example, service). "unknown" is a
	// lack of role information, not an authoritative role assignment.
	node.Role = mergeDiscoveredNodeRole(node.Role, item.Role)
	if strings.TrimSpace(node.Role) == "" {
		node.Role = role
	}
	node.Status = item.Status
	node.LastObservedAt = &observedAt
	node.Metadata = mergeJSONB(node.Metadata, metadata)
	if err := tx.Save(&node).Error; err != nil {
		return node, false, err
	}
	return node, false, nil
}

func mergeDiscoveredNodeRole(existing string, incoming string) string {
	existing = strings.TrimSpace(existing)
	incoming = strings.TrimSpace(incoming)
	if isExplicitDiscoveredNodeRole(incoming) {
		return incoming
	}
	if existing != "" {
		return existing
	}
	return incoming
}

func isExplicitDiscoveredNodeRole(role string) bool {
	role = strings.TrimSpace(role)
	return role != "" && !strings.EqualFold(role, "unknown")
}

func sortedKeys(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func uniqueStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
