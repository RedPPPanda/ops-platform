package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"unicode"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type JobNodeResolveResponse struct {
	ClusterID      uint                            `json:"cluster_id"`
	JobID          string                          `json:"job_id"`
	SourceVariable string                          `json:"source_variable"`
	SourceField    string                          `json:"source_field"`
	RequestedNodes []string                        `json:"requested_nodes"`
	MatchedNodes   []JobNodeResolveItem            `json:"matched_nodes"`
	UnmatchedNodes []string                        `json:"unmatched_nodes"`
	Total          int                             `json:"total"`
	Matched        int                             `json:"matched"`
	Relation       JobMonitoringNodeRelationConfig `json:"relation"`
}

type JobNodeResolveItem struct {
	Name      string      `json:"name"`
	MatchedBy string      `json:"matched_by"`
	Node      models.Node `json:"node"`
}

func ResolveJobNodes(c *gin.Context) {
	monitoringContext, err := jobMonitoringContextFromRequest(c, true)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !monitoringContext.DataSourceFound {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster monitoring data source not found"})
		return
	}

	cluster := monitoringContext.Cluster
	config := parseJobMetricConfig(monitoringContext.DataSourceConfig, monitoringContext.TemplateConfig)
	relation := config.View.NodeRelation
	if relation.SourceField == "" && relation.SourceVariable == "" {
		relation = defaultJobMonitoringNodeRelationConfig()
	}

	jobID := strings.TrimSpace(c.Query("job_id"))
	scope, scopeOK := resolveJobAccessScope(c, "job_read_node_resolve")
	if !scopeOK {
		return
	}
	if scope.SelfOnly {
		if !requireJobOwnershipForScope(c, scope, cluster.ID, jobID) {
			return
		}
	}
	nodeNames := uniqueJobNodeStrings(splitNodeNames(c.Query("nodes")))
	if scope.SelfOnly {
		nodeNames = nil
	}
	if len(nodeNames) == 0 && jobID != "" {
		nodeNames = uniqueJobNodeStrings(jobNodeNamesFromCurrent(cluster.ID, jobID, relation))
	}
	nodeNames = uniqueJobNodeStringsByRelation(nodeNames, relation)

	assetNodes, err := jobmonitoring.NewRepository(database.DB).FindClusterNodes(cluster.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster nodes failed"})
		return
	}

	matched, unmatched := resolveJobNodeAssets(nodeNames, assetNodes, relation)
	c.JSON(http.StatusOK, JobNodeResolveResponse{
		ClusterID:      cluster.ID,
		JobID:          jobID,
		SourceVariable: defaultString(relation.SourceVariable, "job.nodes"),
		SourceField:    defaultString(relation.SourceField, "nodes"),
		RequestedNodes: nodeNames,
		MatchedNodes:   matched,
		UnmatchedNodes: unmatched,
		Total:          len(nodeNames),
		Matched:        len(matched),
		Relation:       relation,
	})
}

func jobNodeNamesFromCurrent(clusterID uint, jobID string, relation JobMonitoringNodeRelationConfig) []string {
	repository := jobmonitoring.NewRepository(database.DB)
	current, _ := repository.FindJobCurrent(clusterID, jobID)
	if current != nil {
		if values := jobNodeNamesFromArchiveValues(current.Values, current.Labels, current.State, current.Reason, relation); len(values) > 0 {
			return values
		}
	}
	history, _ := repository.FindJobHistory(clusterID, jobID)
	if history != nil {
		if values := jobNodeNamesFromArchiveValues(history.Values, history.Labels, history.FinalState, history.Reason, relation); len(values) > 0 {
			return values
		}
	}
	return jobNodeNamesFromHistorySamples(repository, clusterID, jobID)
}

func jobNodeNamesFromArchiveValues(values models.JSONB, labels models.JSONB, state string, reason string, relation JobMonitoringNodeRelationConfig) []string {
	for _, key := range []string{relation.SourceField, relation.SourceVariable, "nodes", "job.nodes"} {
		if values := splitNodeNamesFromAny(values[key]); len(values) > 0 {
			return values
		}
		if values := splitNodeNamesFromAny(labels[key]); len(values) > 0 {
			return values
		}
	}
	if strings.EqualFold(state, "RUNNING") {
		for _, key := range relation.FallbackFields {
			if values := expandSlurmNodeListValues(values[key]); len(values) > 0 {
				return values
			}
			if values := expandSlurmNodeListValues(labels[key]); len(values) > 0 {
				return values
			}
		}
		if values := expandSlurmNodeListValues(reason); len(values) > 0 {
			return values
		}
	}
	return nil
}

func jobNodeNamesFromHistorySamples(repository *jobmonitoring.Repository, clusterID uint, jobID string) []string {
	nodes, err := repository.FindRecentJobNodeNames(clusterID, jobID, 500)
	if err != nil || len(nodes) == 0 {
		return nil
	}
	return uniqueJobNodeStrings(nodes)
}

func clearJobReasonIfItIsNodeList(item *JobMonitoringItem, config jobMetricConfig) {
	if item == nil {
		return
	}
	reasonNodes := expandSlurmNodeList(item.Reason)
	if len(reasonNodes) == 0 {
		return
	}
	if !strings.EqualFold(item.State, "running") {
		if jobReasonLooksLikeNodeList(item.Reason) {
			clearJobItemReasonValues(item)
		}
		return
	}
	if len(item.Nodes) == 0 {
		item.Nodes = uniqueJobNodeStringsByRelation(reasonNodes, config.View.NodeRelation)
		syncJobItemNodeValues(item)
		clearJobItemReasonValues(item)
		return
	}
	nodeIndex := map[string]struct{}{}
	for _, node := range item.Nodes {
		for _, candidate := range normalizeJobNodeCandidates(node, config.View.NodeRelation.Normalizers) {
			if candidate != "" {
				nodeIndex[candidate] = struct{}{}
			}
		}
	}
	if len(nodeIndex) == 0 {
		return
	}
	for _, node := range reasonNodes {
		matched := false
		for _, candidate := range normalizeJobNodeCandidates(node, config.View.NodeRelation.Normalizers) {
			if _, ok := nodeIndex[candidate]; ok {
				matched = true
				break
			}
		}
		if !matched {
			return
		}
	}
	item.Reason = ""
	syncJobItemNodeValues(item)
	clearJobItemReasonValues(item)
}

func jobReasonLooksLikeNodeList(reason string) bool {
	reason = strings.TrimSpace(reason)
	if reason == "" || strings.HasPrefix(reason, "(") {
		return false
	}
	if strings.ContainsAny(reason, "[]:,") {
		return true
	}
	for _, char := range reason {
		if char >= '0' && char <= '9' {
			return true
		}
	}
	return false
}

func clearJobAggregationReasonIfItIsNodeList(group *jobAggregation, config jobMetricConfig) {
	if group == nil {
		return
	}
	before := strings.TrimSpace(group.item.Reason)
	clearJobReasonIfItIsNodeList(&group.item, config)
	if before == "" || strings.TrimSpace(group.item.Reason) != "" {
		return
	}
	for _, key := range []string{"reason", "job.reason"} {
		delete(group.variableValues, key)
	}
}

func clearJobAggregationRuntimeUsageIfNotRunning(group *jobAggregation) {
	if group == nil || jobStateHasRuntimeUsage(group.item.State) {
		return
	}
	if jobAggregationHasRuntimeUsageEvidence(group) {
		return
	}
	group.item.CPU = 0
	group.item.CPUUsagePercent = nil
	group.item.Memory = 0
	group.item.ReadBPS = 0
	group.item.WriteBPS = 0
	group.item.Processes = 0
	group.item.GPUMemory = 0
	group.item.GPUProcesses = 0
	group.item.GPUUsagePercent = nil
	group.item.GPUIndexes = nil
	group.item.GPUUUIDs = nil
	group.item.GPUProcessNames = nil
	group.gpuIdx = map[string]struct{}{}
	group.gpus = map[string]struct{}{}
	group.gpuProcs = map[string]struct{}{}
	group.gpuUtil = map[string]float64{}
	for _, key := range []string{
		"cpu", "cpu_usage", "cpu_usage_percent", "job.cpu_usage_cores", "job.cpu_usage_percent",
		"memory", "job.memory_bytes",
		"read", "read_bps", "job.read_bps",
		"write", "write_bps", "job.write_bps",
		"processes", "job.processes",
		"gpu_memory", "job.gpu_memory_bytes",
		"gpu_processes", "job.gpu_processes",
		"gpu_usage", "gpu_usage_percent", "job.gpu_usage_percent",
		"gpu_indexes", "gpu_uuids", "gpu_process_names", "job.gpu_process_names",
	} {
		delete(group.variableValues, key)
		delete(group.variableSets, key)
	}
}

func jobAggregationHasRuntimeUsageEvidence(group *jobAggregation) bool {
	if group.item.CPU > 0 || group.item.Memory > 0 || group.item.ReadBPS > 0 || group.item.WriteBPS > 0 || group.item.Processes > 0 || group.item.GPUMemory > 0 || group.item.GPUProcesses > 0 {
		return true
	}
	return len(group.programs) > 0 || len(group.gpuIdx) > 0 || len(group.gpus) > 0 || len(group.gpuProcs) > 0
}

func jobStateHasRuntimeUsage(state string) bool {
	switch strings.ToUpper(strings.TrimSpace(state)) {
	case "RUNNING", "COMPLETING", "SIGNALING", "STAGE_OUT":
		return true
	default:
		return false
	}
}

func clearJobItemReasonValues(item *JobMonitoringItem) {
	if item == nil {
		return
	}
	item.Reason = ""
	if item.Values == nil {
		return
	}
	for _, key := range []string{"reason", "job.reason"} {
		delete(item.Values, key)
	}
}

func syncJobItemNodeValues(item *JobMonitoringItem) {
	if item == nil {
		return
	}
	if item.Values == nil {
		item.Values = map[string]any{}
	}
	nodes := append([]string{}, item.Nodes...)
	item.Values["nodes"] = nodes
	item.Values["job.nodes"] = nodes
}

func normalizeJobItemNodes(item *JobMonitoringItem, relation JobMonitoringNodeRelationConfig) {
	if item == nil {
		return
	}
	item.Nodes = uniqueJobNodeStringsByRelation(item.Nodes, relation)
	if item.Values == nil {
		return
	}
	for _, key := range []string{"nodes", "job.nodes"} {
		nodes := splitNodeNamesFromAny(item.Values[key])
		if len(nodes) == 0 {
			continue
		}
		item.Values[key] = uniqueJobNodeStringsByRelation(nodes, relation)
	}
	syncJobItemNodeValues(item)
}

func resolveJobNodeAssets(nodeNames []string, assetNodes []models.Node, relation JobMonitoringNodeRelationConfig) ([]JobNodeResolveItem, []string) {
	index := map[string]JobNodeResolveItem{}
	for _, node := range assetNodes {
		for _, field := range relation.MatchFields {
			for _, value := range nodeMatchFieldValues(node, field) {
				for _, normalized := range normalizeJobNodeCandidates(value, relation.Normalizers) {
					if normalized == "" {
						continue
					}
					if _, exists := index[normalized]; !exists {
						index[normalized] = JobNodeResolveItem{MatchedBy: field, Node: node}
					}
				}
			}
		}
	}

	matched := make([]JobNodeResolveItem, 0, len(nodeNames))
	unmatched := make([]string, 0)
	seenNodeIDs := map[uint]struct{}{}
	for _, name := range nodeNames {
		item, ok := findNodeMatch(name, relation.Normalizers, index)
		if !ok {
			unmatched = append(unmatched, name)
			continue
		}
		if _, exists := seenNodeIDs[item.Node.ID]; exists {
			continue
		}
		seenNodeIDs[item.Node.ID] = struct{}{}
		item.Name = name
		matched = append(matched, item)
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].Node.Hostname < matched[j].Node.Hostname
	})
	sort.Strings(unmatched)
	return matched, unmatched
}

func findNodeMatch(name string, normalizers []string, index map[string]JobNodeResolveItem) (JobNodeResolveItem, bool) {
	for _, candidate := range normalizeJobNodeCandidates(name, normalizers) {
		if item, ok := index[candidate]; ok {
			return item, true
		}
	}
	return JobNodeResolveItem{}, false
}

func nodeMatchFieldValues(node models.Node, field string) []string {
	switch strings.TrimSpace(field) {
	case "hostname", "host", "node":
		return []string{node.Hostname}
	case "management_ip":
		return []string{node.ManagementIP}
	case "service_ip":
		return []string{node.ServiceIP}
	default:
		return nil
	}
}

func normalizeJobNodeCandidates(value string, normalizers []string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	candidates := []string{value}
	for _, normalizer := range normalizers {
		switch strings.TrimSpace(normalizer) {
		case "trim_instance_port":
			candidates = append(candidates, hostnameFromInstance(value))
		case "short_hostname":
			if index := strings.Index(value, "."); index > 0 {
				candidates = append(candidates, value[:index])
			}
		}
	}
	for _, candidate := range append([]string{}, candidates...) {
		candidates = append(candidates, strings.ToLower(strings.TrimSpace(candidate)))
	}
	seen := map[string]struct{}{}
	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if _, exists := seen[candidate]; exists {
			continue
		}
		seen[candidate] = struct{}{}
		result = append(result, candidate)
	}
	return result
}

func splitNodeNames(raw string) []string {
	parts := splitTopLevelNodeNameFields(raw)
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		value := strings.TrimSpace(part)
		if value == "" {
			continue
		}
		if expanded := expandSlurmNodeList(value); len(expanded) > 0 {
			result = append(result, expanded...)
		} else {
			result = append(result, value)
		}
	}
	return result
}

func splitTopLevelNodeNameFields(value string) []string {
	result := []string{}
	start := 0
	depth := 0
	for index, char := range value {
		switch char {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 && (char == ',' || char == ';' || unicode.IsSpace(char)) {
				result = append(result, value[start:index])
				start = index + len(string(char))
			}
		}
	}
	result = append(result, value[start:])
	return result
}

func splitNodeNamesFromAny(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := strings.TrimSpace(toJobNodeString(item)); text != "" {
				result = append(result, text)
			}
		}
		return result
	case string:
		return splitNodeNames(typed)
	default:
		return nil
	}
}

func expandSlurmNodeListValues(value any) []string {
	switch typed := value.(type) {
	case string:
		return expandSlurmNodeList(typed)
	default:
		return splitNodeNamesFromAny(value)
	}
}

func expandSlurmNodeList(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" || strings.HasPrefix(value, "(") {
		return nil
	}
	items := splitTopLevelComma(value)
	result := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		open := strings.Index(item, "[")
		close := strings.LastIndex(item, "]")
		if open < 1 || close <= open {
			result = append(result, item)
			continue
		}
		prefix := item[:open]
		for _, part := range strings.Split(item[open+1:close], ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if strings.Contains(part, "-") {
				result = append(result, expandSlurmNodeRange(prefix, part)...)
				continue
			}
			result = append(result, prefix+part)
		}
	}
	return uniqueJobNodeStrings(result)
}

func splitTopLevelComma(value string) []string {
	result := []string{}
	start := 0
	depth := 0
	for index, char := range value {
		switch char {
		case '[':
			depth++
		case ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				result = append(result, value[start:index])
				start = index + 1
			}
		}
	}
	result = append(result, value[start:])
	return result
}

func expandSlurmNodeRange(prefix string, value string) []string {
	parts := strings.SplitN(value, "-", 2)
	if len(parts) != 2 {
		return []string{prefix + strings.TrimSpace(value)}
	}
	startText := strings.TrimSpace(parts[0])
	endText := strings.TrimSpace(parts[1])
	start, startOK := parseSlurmNodeNumber(startText)
	end, endOK := parseSlurmNodeNumber(endText)
	if !startOK || !endOK || start > end || end-start > 10000 {
		return []string{prefix + strings.TrimSpace(value)}
	}
	width := max(len(startText), len(endText))
	result := make([]string, 0, end-start+1)
	for current := start; current <= end; current++ {
		result = append(result, fmt.Sprintf("%s%0*d", prefix, width, current))
	}
	return result
}

func parseSlurmNodeNumber(value string) (int, bool) {
	var result int
	if value == "" {
		return 0, false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return 0, false
		}
		result = result*10 + int(char-'0')
	}
	return result, true
}

func toJobNodeString(value any) string {
	if value == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if isBlankJobNodeName(text) {
		return ""
	}
	return text
}

func uniqueJobNodeStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if isBlankJobNodeName(value) {
			continue
		}
		key := strings.ToLower(value)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, value)
	}
	return result
}

func uniqueJobNodeStringsByRelation(values []string, relation JobMonitoringNodeRelationConfig) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if isBlankJobNodeName(value) {
			continue
		}
		key := ""
		for _, candidate := range normalizeJobNodeCandidates(value, relation.Normalizers) {
			if candidate != "" {
				key = strings.ToLower(candidate)
			}
		}
		if key == "" {
			key = strings.ToLower(value)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, value)
	}
	return result
}

func isBlankJobNodeName(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "nil", "<nil>", "null", "<null>", "none", "<none>", "nan":
		return true
	default:
		return false
	}
}
