package api

import (
	"fmt"

	"ops-platform/backend/internal/models"
)

func selectorMatchesCluster(selector models.JSONB, cluster models.Cluster) bool {
	if len(selector) == 0 {
		return false
	}
	values := mergeJSONB(cluster.Labels, cluster.Metadata)
	values["code"] = cluster.Code
	values["name"] = cluster.Name
	values["environment"] = cluster.Environment
	values["type"] = cluster.Type
	values["status"] = cluster.Status
	return selectorMatchesValues(selector, values)
}

func selectorMatchesNode(selector models.JSONB, node models.Node) bool {
	if len(selector) == 0 {
		return false
	}
	values := mergeJSONB(node.Labels, node.Metadata)
	values["hostname"] = node.Hostname
	values["role"] = node.Role
	values["status"] = node.Status
	values["management_ip"] = node.ManagementIP
	return selectorMatchesValues(selector, values)
}

func selectorMatchesValues(selector models.JSONB, values models.JSONB) bool {
	for key, expected := range selector {
		actual, ok := values[key]
		if !ok || fmt.Sprint(actual) != fmt.Sprint(expected) {
			return false
		}
	}
	return true
}
