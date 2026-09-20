package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type monitorSourceDuplicateConsumer struct {
	TargetType   string `json:"target_type"`
	TargetKey    string `json:"target_key"`
	Title        string `json:"title"`
	RelationType string `json:"relation_type,omitempty"`
	Path         string `json:"path,omitempty"`
}

type monitorSourceDuplicateMember struct {
	Key                     string                           `json:"key"`
	Name                    string                           `json:"name"`
	Origin                  string                           `json:"origin"`
	DataSource              string                           `json:"data_source"`
	ValueType               string                           `json:"value_type"`
	Unit                    string                           `json:"unit"`
	OutputFields            []string                         `json:"output_fields"`
	IdentitySignature       string                           `json:"identity_signature"`
	TransformationSignature string                           `json:"transformation_signature"`
	Enabled                 bool                             `json:"enabled"`
	Published               bool                             `json:"published"`
	LatestIdentities        int64                            `json:"latest_identities"`
	HistorySamples          int64                            `json:"history_samples"`
	Consumers               []monitorSourceDuplicateConsumer `json:"consumers"`
}

type monitorSourceDuplicateGroup struct {
	Query                     string                         `json:"query"`
	Members                   []monitorSourceDuplicateMember `json:"members"`
	SameDataSource            bool                           `json:"same_data_source"`
	SameValueContract         bool                           `json:"same_value_contract"`
	SameIdentity              bool                           `json:"same_identity"`
	SameTransformation        bool                           `json:"same_transformation"`
	SameOutputFields          bool                           `json:"same_output_fields"`
	SourceSharingCandidate    bool                           `json:"source_sharing_candidate"`
	ConsumerMigrationRequired bool                           `json:"consumer_migration_required"`
	Assessment                string                         `json:"assessment"`
	Reason                    string                         `json:"reason"`
}

type monitorSourceSharedAlias struct {
	Key                string                           `json:"key"`
	SourceVariableKey  string                           `json:"source_variable_key"`
	SameQuery          bool                             `json:"same_query"`
	SameValueContract  bool                             `json:"same_value_contract"`
	SameIdentity       bool                             `json:"same_identity"`
	SameTransformation bool                             `json:"same_transformation"`
	SourceEnabled      bool                             `json:"source_enabled"`
	LatestIdentities   int64                            `json:"latest_identities"`
	HistorySamples     int64                            `json:"history_samples"`
	Consumers          []monitorSourceDuplicateConsumer `json:"consumers"`
	Status             string                           `json:"status"`
}

// AuditMonitorSourceDuplicates explains whether identical PromQL represents
// an actually shareable source contract. It reads active published snapshots
// and current configuration references, and never changes definitions,
// variables, bindings, samples, or consumers.
func AuditMonitorSourceDuplicates(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load existing query rules failed"})
		return
	}
	var definitions []models.MonitorDefinition
	if err := database.DB.Preload("DataSource").Preload("FieldMappings").Preload("ConsumerBindings").Order("key").Find(&definitions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitor definitions failed"})
		return
	}
	runtimeDefinitions, err := monitorSourceRuntimeDefinitions(definitions)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var variables []models.PlatformVariable
	if err := database.DB.Preload("DataSource").Where("definition_source = ?", platformVariableDefinitionSource).Order("key").Find(&variables).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load existing query rules failed"})
		return
	}
	items := buildMonitorSourceCatalog(runtimeDefinitions, variables, jobMonitoringTemplateViews())
	groups, err := buildMonitorSourceDuplicateImpact(items, runtimeDefinitions, variables)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "build duplicate source impact failed"})
		return
	}
	sharedAliases, err := buildMonitorSourceSharedAliases(variables)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "build shared source aliases failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"mode":                  "active_runtime_duplicate_source_audit",
		"runtime_effect":        "read_only",
		"generated_at":          time.Now(),
		"groups":                groups,
		"total":                 len(groups),
		"shared_source_aliases": sharedAliases,
		"shared_source_total":   len(sharedAliases),
	})
}

func monitorSourceRuntimeDefinitions(definitions []models.MonitorDefinition) ([]models.MonitorDefinition, error) {
	result := make([]models.MonitorDefinition, 0, len(definitions))
	for _, base := range definitions {
		if base.PublishedVersionID == nil || *base.PublishedVersionID == 0 {
			result = append(result, base)
			continue
		}
		active, mappings, _, err := loadPublishedMonitorDefinition(base.ID)
		if err != nil {
			return nil, err
		}
		active.DataSource = base.DataSource
		active.FieldMappings = mappings
		result = append(result, active)
	}
	return result, nil
}

func buildMonitorSourceDuplicateImpact(items []monitorSourceCatalogItem, definitions []models.MonitorDefinition, variables []models.PlatformVariable) ([]monitorSourceDuplicateGroup, error) {
	definitionByID := map[uint]models.MonitorDefinition{}
	for _, definition := range definitions {
		definitionByID[definition.ID] = definition
	}
	variableByID := map[uint]models.PlatformVariable{}
	for _, variable := range variables {
		variableByID[variable.ID] = variable
	}
	grouped := map[string][]monitorSourceCatalogItem{}
	for _, item := range items {
		fingerprint := strings.Join(strings.Fields(item.Query), " ")
		if item.DuplicateQuery && fingerprint != "" {
			grouped[fingerprint] = append(grouped[fingerprint], item)
		}
	}
	queries := make([]string, 0, len(grouped))
	for query := range grouped {
		queries = append(queries, query)
	}
	sort.Strings(queries)
	groups := make([]monitorSourceDuplicateGroup, 0, len(queries))
	for _, query := range queries {
		group := monitorSourceDuplicateGroup{Query: query, Members: []monitorSourceDuplicateMember{}}
		for _, item := range grouped[query] {
			member := monitorSourceDuplicateMember{
				Key: item.Key, Name: item.Name, Origin: item.Origin, DataSource: item.DataSource,
				ValueType: item.ValueType, Unit: item.Unit, OutputFields: append([]string{}, item.OutputFields...),
				Enabled: item.Enabled, Published: item.Published, Consumers: []monitorSourceDuplicateConsumer{},
			}
			if item.Origin == "monitor_definition" {
				definition := definitionByID[item.DefinitionID]
				member.IdentitySignature = monitorDefinitionIdentitySignature(definition.FieldMappings)
				member.TransformationSignature = monitorDefinitionMappingSignature(definition.FieldMappings)
				member.Consumers = monitorDefinitionDuplicateConsumers(definition)
				if err := database.DB.Model(&models.MonitorDefinitionCurrent{}).Where("monitor_definition_id = ?", definition.ID).Count(&member.LatestIdentities).Error; err != nil {
					return nil, err
				}
				if err := database.DB.Model(&models.MonitorDefinitionSample{}).Where("monitor_definition_id = ?", definition.ID).Count(&member.HistorySamples).Error; err != nil {
					return nil, err
				}
			} else {
				variable := variableByID[item.PlatformVariableID]
				member.IdentitySignature = platformVariableIdentitySignature(variable)
				member.TransformationSignature = platformVariableTransformationSignature(variable)
				if err := database.DB.Model(&models.PlatformVariableLatestSample{}).Where("variable_id = ?", variable.ID).Count(&member.LatestIdentities).Error; err != nil {
					return nil, err
				}
				if err := database.DB.Model(&models.PlatformVariableSample{}).Where("variable_id = ?", variable.ID).Count(&member.HistorySamples).Error; err != nil {
					return nil, err
				}
				references, err := platformVariableReferences(variable)
				if err != nil {
					return nil, err
				}
				for _, reference := range references {
					member.Consumers = append(member.Consumers, monitorSourceDuplicateConsumer{
						TargetType: reference.SourceType, TargetKey: sourceReferenceKey(reference), Title: reference.SourceName,
						RelationType: reference.RelationType, Path: reference.Path,
					})
				}
			}
			sort.Slice(member.Consumers, func(i, j int) bool {
				if member.Consumers[i].TargetType != member.Consumers[j].TargetType {
					return member.Consumers[i].TargetType < member.Consumers[j].TargetType
				}
				if member.Consumers[i].TargetKey != member.Consumers[j].TargetKey {
					return member.Consumers[i].TargetKey < member.Consumers[j].TargetKey
				}
				return member.Consumers[i].Path < member.Consumers[j].Path
			})
			group.Members = append(group.Members, member)
		}
		sort.Slice(group.Members, func(i, j int) bool { return group.Members[i].Key < group.Members[j].Key })
		assessMonitorSourceDuplicateGroup(&group)
		groups = append(groups, group)
	}
	return groups, nil
}

func sourceReferenceKey(reference PlatformVariableReference) string {
	if reference.SourceID == 0 {
		return reference.SourceName
	}
	return reference.SourceType + ":" + jsonNumber(reference.SourceID)
}

func jsonNumber(value uint) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func monitorDefinitionDuplicateConsumers(definition models.MonitorDefinition) []monitorSourceDuplicateConsumer {
	dependencies := monitorDefinitionDependencyProjection(definition, definition.FieldMappings)
	draft := []models.MonitorDefinitionDependency{}
	appendMonitorDefinitionReverseDependencies(definition.ID, &draft, &dependencies)
	result := []monitorSourceDuplicateConsumer{}
	seen := map[string]struct{}{}
	for _, dependency := range dependencies {
		if dependency.Direction != "downstream" || (dependency.TargetType != "consumer" && dependency.TargetType != "monitor_definition") {
			continue
		}
		key := dependency.TargetType + "|" + dependency.TargetKey
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, monitorSourceDuplicateConsumer{TargetType: dependency.TargetType, TargetKey: dependency.TargetKey, Title: dependency.Title})
	}
	return result
}

func monitorDefinitionIdentitySignature(mappings []models.MonitorFieldMapping) string {
	parts := []string{}
	for _, mapping := range mappings {
		if mapping.UniqueKeyPart || mapping.Role == "identity" {
			parts = append(parts, mapping.FieldKey+"<-"+mapping.SourceKind+":"+mapping.SourceKey)
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

func monitorDefinitionMappingSignature(mappings []models.MonitorFieldMapping) string {
	parts := make([]string, 0, len(mappings))
	for _, mapping := range mappings {
		parts = append(parts, strings.Join([]string{mapping.FieldKey, mapping.SourceKind, mapping.SourceKey, mapping.ValueType, mapping.Unit, mapping.Role}, "|"))
	}
	sort.Strings(parts)
	return strings.Join(parts, ";")
}

func platformVariableIdentitySignature(variable models.PlatformVariable) string {
	rule, _ := configMap(variable.Config, "extract_rule")
	return configString(rule, "subject_type", "") + "|" + configString(rule, "subject_key", "")
}

func platformVariableTransformationSignature(variable models.PlatformVariable) string {
	rule, _ := configMap(variable.Config, "extract_rule")
	raw, _ := json.Marshal(rule)
	return string(raw)
}

func assessMonitorSourceDuplicateGroup(group *monitorSourceDuplicateGroup) {
	group.SameDataSource = duplicateMembersSame(group.Members, func(item monitorSourceDuplicateMember) string { return item.DataSource })
	group.SameValueContract = duplicateMembersSame(group.Members, func(item monitorSourceDuplicateMember) string { return item.ValueType + "|" + item.Unit })
	group.SameIdentity = duplicateMembersSame(group.Members, func(item monitorSourceDuplicateMember) string { return item.IdentitySignature })
	group.SameTransformation = duplicateMembersSame(group.Members, func(item monitorSourceDuplicateMember) string { return item.TransformationSignature })
	group.SameOutputFields = duplicateMembersSame(group.Members, func(item monitorSourceDuplicateMember) string { return strings.Join(item.OutputFields, "|") })
	switch {
	case !group.SameDataSource:
		group.Assessment = "keep_separate_data_source"
		group.Reason = "identical query text resolves through different data sources"
	case !group.SameIdentity:
		group.Assessment = "keep_separate_identity"
		group.Reason = "identical query feeds different subject identities"
	case !group.SameValueContract || !group.SameTransformation:
		group.Assessment = "keep_separate_contract"
		group.Reason = "identical query has different value or extraction contracts"
	case group.SameOutputFields && duplicateGroupHasDefinition(group.Members):
		group.SourceSharingCandidate = true
		group.ConsumerMigrationRequired = true
		group.Assessment = "duplicate_definition_candidate"
		group.Reason = "published definitions have the same source and output contract; downstream dependencies must migrate before consolidation"
	default:
		group.SourceSharingCandidate = true
		group.ConsumerMigrationRequired = true
		group.Assessment = "shared_query_candidate_keep_outputs"
		group.Reason = "source contract is equal but stable output keys and consumers must remain compatible"
	}
}

func duplicateMembersSame(members []monitorSourceDuplicateMember, value func(monitorSourceDuplicateMember) string) bool {
	if len(members) < 2 {
		return true
	}
	first := value(members[0])
	for _, member := range members[1:] {
		if value(member) != first {
			return false
		}
	}
	return true
}

func duplicateGroupHasDefinition(members []monitorSourceDuplicateMember) bool {
	for _, member := range members {
		if member.Origin == "monitor_definition" {
			return true
		}
	}
	return false
}

func buildMonitorSourceSharedAliases(variables []models.PlatformVariable) ([]monitorSourceSharedAlias, error) {
	byKey := map[string]models.PlatformVariable{}
	for _, variable := range variables {
		byKey[variable.Key] = variable
	}
	aliases := []monitorSourceSharedAlias{}
	for _, variable := range variables {
		sourceKey := strings.TrimSpace(configString(variable.Config, "source_variable_key", ""))
		if sourceKey == "" {
			continue
		}
		alias := monitorSourceSharedAlias{Key: variable.Key, SourceVariableKey: sourceKey, Consumers: []monitorSourceDuplicateConsumer{}, Status: "invalid_source"}
		source, exists := byKey[sourceKey]
		if exists {
			alias.SourceEnabled = source.Enabled
			alias.SameQuery = strings.Join(strings.Fields(configString(variable.Config, "query", "")), " ") == strings.Join(strings.Fields(configString(source.Config, "query", "")), " ")
			alias.SameValueContract = variable.ValueType == source.ValueType && variable.Unit == source.Unit
			alias.SameIdentity = platformVariableIdentitySignature(variable) == platformVariableIdentitySignature(source)
			alias.SameTransformation = platformVariableTransformationSignature(variable) == platformVariableTransformationSignature(source)
			if alias.SourceEnabled && alias.SameQuery && alias.SameValueContract && alias.SameIdentity && alias.SameTransformation {
				alias.Status = "active_shared_source"
			} else {
				alias.Status = "contract_mismatch"
			}
		}
		if err := database.DB.Model(&models.PlatformVariableLatestSample{}).Where("variable_id = ?", variable.ID).Count(&alias.LatestIdentities).Error; err != nil {
			return nil, err
		}
		if err := database.DB.Model(&models.PlatformVariableSample{}).Where("variable_id = ?", variable.ID).Count(&alias.HistorySamples).Error; err != nil {
			return nil, err
		}
		references, err := platformVariableReferences(variable)
		if err != nil {
			return nil, err
		}
		for _, reference := range references {
			alias.Consumers = append(alias.Consumers, monitorSourceDuplicateConsumer{
				TargetType: reference.SourceType, TargetKey: sourceReferenceKey(reference), Title: reference.SourceName,
				RelationType: reference.RelationType, Path: reference.Path,
			})
		}
		aliases = append(aliases, alias)
	}
	sort.Slice(aliases, func(i, j int) bool { return aliases[i].Key < aliases[j].Key })
	return aliases, nil
}
