package automation

import (
	"fmt"
	"regexp"
	"strings"

	"ops-platform/backend/internal/models"
)

var identifierPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,127}$`)
var templateReferencePattern = regexp.MustCompile(`\{\{\s*([A-Za-z][A-Za-z0-9_-]*(?:\.[A-Za-z][A-Za-z0-9_-]*)+)\s*\}\}`)

func ValidateDefinition(definition Definition, registry *Registry) ValidationResult {
	issues := []ValidationIssue{}
	add := func(path, code, message string) {
		issues = append(issues, ValidationIssue{Path: path, Code: code, Message: message})
	}
	if definition.SchemaVersion != DefinitionSchemaVersion {
		add("schema_version", "unsupported_schema_version", fmt.Sprintf("schema_version must be %d", DefinitionSchemaVersion))
	}
	if len(definition.Nodes) == 0 {
		add("nodes", "nodes_required", "workflow requires at least one node")
		return ValidationResult{Valid: false, Issues: issues}
	}

	nodes := make(map[string]Node, len(definition.Nodes))
	indegree := make(map[string]int, len(definition.Nodes))
	adjacency := make(map[string][]string, len(definition.Nodes))
	for index, node := range definition.Nodes {
		path := fmt.Sprintf("nodes[%d]", index)
		if !identifierPattern.MatchString(node.ID) {
			add(path+".id", "invalid_node_id", "node id must start with a letter and contain only letters, numbers, _ or -")
		}
		if _, exists := nodes[node.ID]; exists {
			add(path+".id", "duplicate_node_id", "node id must be unique")
		}
		nodes[node.ID] = node
		indegree[node.ID] = 0
		nodeType, ok := registry.Find(strings.TrimSpace(node.Type))
		if !ok {
			add(path+".type", "unknown_node_type", "node type is not registered")
			continue
		}
		for _, field := range nodeType.Config {
			if field.Required && configValueMissing(node.Config, field.Key) {
				add(path+".config."+field.Key, "required_config", field.Title+" is required")
			}
		}
		if node.Retry.MaxAttempts < 0 || node.Retry.MaxAttempts > 20 {
			add(path+".retry.max_attempts", "invalid_retry", "max_attempts must be between 0 and 20")
		}
	}

	edgeIDs := map[string]struct{}{}
	for index, edge := range definition.Edges {
		path := fmt.Sprintf("edges[%d]", index)
		if edge.ID == "" {
			add(path+".id", "edge_id_required", "edge id is required")
		} else if _, exists := edgeIDs[edge.ID]; exists {
			add(path+".id", "duplicate_edge_id", "edge id must be unique")
		}
		edgeIDs[edge.ID] = struct{}{}
		from, fromOK := nodes[edge.From]
		if !fromOK {
			add(path+".from", "unknown_edge_source", "edge source node does not exist")
		}
		if _, ok := nodes[edge.To]; !ok {
			add(path+".to", "unknown_edge_target", "edge target node does not exist")
		}
		if fromOK {
			if nodeType, ok := registry.Find(from.Type); ok && edge.Route != "" && !contains(nodeType.Routes, edge.Route) {
				add(path+".route", "unsupported_route", "route is not supported by source node")
			}
		}
		if fromOK {
			if _, ok := nodes[edge.To]; ok {
				adjacency[edge.From] = append(adjacency[edge.From], edge.To)
				indegree[edge.To]++
			}
		}
	}

	entries := []string{}
	for nodeID, degree := range indegree {
		if degree == 0 {
			entries = append(entries, nodeID)
		}
	}
	if len(entries) != 1 {
		add("nodes", "single_entry_required", "workflow must have exactly one entry node")
	}
	if len(entries) == 1 {
		if nodeType, ok := registry.Find(nodes[entries[0]].Type); !ok || !nodeType.Trigger {
			add("nodes."+entries[0], "entry_must_be_trigger", "entry node must be a trigger")
		}
	}
	visited := topologicalVisit(entries, adjacency, indegree)
	if len(visited) != len(nodes) {
		add("edges", "cycle_or_unreachable_nodes", "workflow contains a cycle or unreachable nodes")
	}
	validateTemplateReferences(definition, nodes, registry, add)
	return ValidationResult{Valid: len(issues) == 0, Issues: issues}
}

func validateTemplateReferences(definition Definition, nodes map[string]Node, registry *Registry, add func(string, string, string)) {
	parents := map[string][]string{}
	for _, edge := range definition.Edges {
		parents[edge.To] = append(parents[edge.To], edge.From)
	}
	for nodeIndex, node := range definition.Nodes {
		ancestors := ancestorNodeIDs(node.ID, parents)
		for key, raw := range node.Config {
			text, ok := raw.(string)
			if !ok {
				continue
			}
			for _, match := range templateReferencePattern.FindAllStringSubmatch(text, -1) {
				path := match[1]
				parts := strings.SplitN(path, ".", 2)
				source, exists := nodes[parts[0]]
				issuePath := fmt.Sprintf("nodes[%d].config.%s", nodeIndex, key)
				if !exists {
					add(issuePath, "unknown_context_node", "referenced node does not exist: "+parts[0])
					continue
				}
				if _, upstream := ancestors[source.ID]; !upstream {
					add(issuePath, "context_node_not_upstream", "referenced node is not upstream: "+source.ID)
					continue
				}
				nodeType, found := registry.Find(source.Type)
				if found && !nodeType.DynamicOutputs && !nodeTypeHasOutput(nodeType, parts[1]) {
					add(issuePath, "unknown_context_field", "referenced field is not declared by node: "+path)
				}
			}
		}
	}
}

func ancestorNodeIDs(nodeID string, parents map[string][]string) map[string]struct{} {
	result := map[string]struct{}{}
	queue := append([]string(nil), parents[nodeID]...)
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if _, exists := result[current]; exists {
			continue
		}
		result[current] = struct{}{}
		queue = append(queue, parents[current]...)
	}
	return result
}

func nodeTypeHasOutput(nodeType NodeType, path string) bool {
	for _, field := range nodeType.OutputSchema {
		if field.Path == path {
			return true
		}
	}
	topLevel := strings.SplitN(path, ".", 2)[0]
	return contains(nodeType.Outputs, topLevel)
}

func configValueMissing(config models.JSONB, key string) bool {
	if config == nil {
		return true
	}
	value, ok := config[key]
	if !ok || value == nil {
		return true
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text) == ""
	}
	if values, ok := value.([]any); ok {
		return len(values) == 0
	}
	return false
}

func topologicalVisit(entries []string, adjacency map[string][]string, indegree map[string]int) map[string]struct{} {
	degrees := make(map[string]int, len(indegree))
	for key, value := range indegree {
		degrees[key] = value
	}
	queue := append([]string(nil), entries...)
	visited := map[string]struct{}{}
	for len(queue) > 0 {
		node := queue[0]
		queue = queue[1:]
		if _, ok := visited[node]; ok {
			continue
		}
		visited[node] = struct{}{}
		for _, target := range adjacency[node] {
			degrees[target]--
			if degrees[target] == 0 {
				queue = append(queue, target)
			}
		}
	}
	return visited
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
