package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type PlatformVariableSchemaOption struct {
	Label       string `json:"label"`
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
}

type PlatformVariableSchemaResponse struct {
	SourceTypes          []PlatformVariableSchemaOption `json:"source_types"`
	ValueTypes           []PlatformVariableSchemaOption `json:"value_types"`
	Categories           []PlatformVariableSchemaOption `json:"categories"`
	ParameterKinds       []PlatformVariableSchemaOption `json:"parameter_kinds"`
	ParameterKindSchemas []PlatformVariableKindSchema   `json:"parameter_kind_schemas"`
	RuntimeTypes         []PlatformVariableSchemaOption `json:"runtime_types"`
	ParameterRoles       []PlatformVariableSchemaOption `json:"parameter_roles"`
	AvailabilityScopes   []PlatformVariableSchemaOption `json:"availability_scopes"`
	AvailabilityContexts []PlatformVariableSchemaOption `json:"availability_contexts"`
	AvailabilityVisibles []PlatformVariableSchemaOption `json:"availability_visibilities"`
	Formatters           []PlatformVariableSchemaOption `json:"formatters"`
	OnErrorStrategies    []PlatformVariableSchemaOption `json:"on_error_strategies"`
	Defaults             PlatformVariableSchemaDefaults `json:"defaults"`
}

type PlatformVariableSchemaDefaults struct {
	SourceType        string `json:"source_type"`
	ValueType         string `json:"value_type"`
	ManagedBy         string `json:"managed_by"`
	Visibility        string `json:"visibility"`
	RefreshSeconds    int    `json:"refresh_seconds"`
	RetentionSeconds  int    `json:"retention_seconds"`
	Priority          int    `json:"priority"`
	AvailabilityScope string `json:"availability_scope"`
	AvailabilityVis   string `json:"availability_visibility"`
	CacheTTLSeconds   int    `json:"cache_ttl_seconds"`
	OnError           string `json:"on_error"`
}

type PlatformVariableKindSchema struct {
	Kind         string                        `json:"kind"`
	Label        string                        `json:"label"`
	Description  string                        `json:"description,omitempty"`
	SourceTypes  []string                      `json:"source_types,omitempty"`
	RuntimeTypes []string                      `json:"runtime_types,omitempty"`
	Required     []string                      `json:"required,omitempty"`
	Fields       []PlatformVariableFieldSchema `json:"fields"`
}

type PlatformVariableFieldSchema struct {
	Key             string   `json:"key"`
	Label           string   `json:"label"`
	Section         string   `json:"section"`
	Required        bool     `json:"required"`
	ValidationLevel string   `json:"validation_level,omitempty"`
	ValueType       string   `json:"value_type,omitempty"`
	Description     string   `json:"description,omitempty"`
	AppliesTo       []string `json:"applies_to,omitempty"`
}

func GetPlatformVariableSchema(c *gin.Context) {
	c.JSON(http.StatusOK, platformVariableSchemaMetadata())
}

func platformVariableSchemaMetadata() PlatformVariableSchemaResponse {
	return PlatformVariableSchemaResponse{
		SourceTypes: []PlatformVariableSchemaOption{
			{Label: "Prometheus 查询", Value: "promql", Description: "从 Prometheus 查询样本生成平台参数。"},
			{Label: "基于参数生成", Value: "transform", Description: "基于已有平台参数做转换、聚合或规则判断。"},
		},
		ValueTypes: []PlatformVariableSchemaOption{
			{Label: "数值", Value: "number"},
			{Label: "文本", Value: "string"},
			{Label: "布尔", Value: "bool"},
			{Label: "枚举", Value: "enum"},
			{Label: "表格", Value: "table"},
			{Label: "查询", Value: "query"},
		},
		Categories: []PlatformVariableSchemaOption{
			{Label: "作业", Value: "job"},
			{Label: "节点", Value: "node"},
			{Label: "集群", Value: "cluster"},
			{Label: "存储", Value: "storage"},
			{Label: "GPU", Value: "gpu"},
			{Label: "硬件", Value: "hardware"},
			{Label: "用户", Value: "user"},
			{Label: "监控", Value: "monitoring"},
			{Label: "数据源", Value: "datasource"},
			{Label: "调度器", Value: "scheduler"},
			{Label: "派生", Value: "derived"},
			{Label: "自定义", Value: "custom"},
		},
		ParameterKinds: []PlatformVariableSchemaOption{
			{Label: "Prometheus 查询", Value: "metric_query"},
			{Label: "对象身份", Value: "object_identity"},
			{Label: "对象字段", Value: "object_field"},
			{Label: "派生参数", Value: "derived"},
			{Label: "聚合规则", Value: "aggregation_rule"},
			{Label: "展示参数", Value: "display"},
			{Label: "Top 配置", Value: "top"},
			{Label: "汇总配置", Value: "summary"},
			{Label: "调度规则", Value: "scheduler_rule"},
			{Label: "发现规则", Value: "discovery_rule"},
			{Label: "常量", Value: "constant"},
		},
		ParameterKindSchemas: platformVariableKindSchemas(),
		RuntimeTypes: []PlatformVariableSchemaOption{
			{Label: "PromQL", Value: "promql"},
			{Label: "转换参数", Value: "transform"},
			{Label: "作业监控", Value: "job_monitoring"},
			{Label: "节点健康", Value: "node_health"},
			{Label: "数据源规则", Value: "datasource"},
			{Label: "调度规则", Value: "scheduler"},
		},
		ParameterRoles: []PlatformVariableSchemaOption{
			{Label: "身份", Value: "identity"},
			{Label: "来源", Value: "source"},
			{Label: "字段", Value: "field"},
			{Label: "规则", Value: "rule"},
			{Label: "汇总", Value: "summary"},
			{Label: "Top", Value: "top"},
			{Label: "辅助", Value: "support"},
			{Label: "配置", Value: "config"},
		},
		AvailabilityScopes: []PlatformVariableSchemaOption{
			{Label: "全局", Value: "global"},
			{Label: "对象", Value: "subject"},
			{Label: "集群", Value: "cluster"},
			{Label: "内部", Value: "internal"},
		},
		AvailabilityContexts: []PlatformVariableSchemaOption{
			{Label: "作业监控", Value: "job_monitoring"},
			{Label: "节点健康", Value: "node_health"},
			{Label: "监控看板", Value: "dashboard"},
			{Label: "告警", Value: "alert"},
			{Label: "报表", Value: "report"},
			{Label: "调度", Value: "scheduler"},
		},
		AvailabilityVisibles: []PlatformVariableSchemaOption{
			{Label: "普通", Value: "normal"},
			{Label: "高级", Value: "advanced"},
			{Label: "内部", Value: "internal"},
		},
		Formatters: []PlatformVariableSchemaOption{
			{Label: "字节", Value: "bytes"},
			{Label: "百分比", Value: "percent"},
			{Label: "时长", Value: "duration"},
			{Label: "时间", Value: "time"},
			{Label: "整数", Value: "integer"},
			{Label: "列表", Value: "list"},
		},
		OnErrorStrategies: []PlatformVariableSchemaOption{
			{Label: "保留上次值", Value: "keep_last"},
			{Label: "置为空", Value: "empty"},
			{Label: "标记错误", Value: "mark_error"},
		},
		Defaults: PlatformVariableSchemaDefaults{
			SourceType:        "promql",
			ValueType:         "string",
			ManagedBy:         "user",
			Visibility:        "normal",
			RefreshSeconds:    60,
			RetentionSeconds:  604800,
			Priority:          100,
			AvailabilityScope: "global",
			AvailabilityVis:   "normal",
			CacheTTLSeconds:   60,
			OnError:           "keep_last",
		},
	}
}

func platformVariableKindSchemas() []PlatformVariableKindSchema {
	common := []PlatformVariableFieldSchema{
		blockingField("config.parameter_kind", "参数类型", "basic", "string", "声明该参数在平台变量生命周期中的语义类型。"),
		blockingField("config.runtime_type", "运行类型", "basic", "string", "声明参数由 PromQL、转换、作业监控或其他运行器处理。"),
		blockingField("config.parameter_role", "参数角色", "basic", "string", "声明参数是身份、来源、字段、规则、汇总还是配置。"),
		blockingField("config.subject_type", "对象域", "basic", "string", "声明参数关联的对象域，例如 job、node、cluster。"),
		blockingField("config.availability", "可用性", "call", "object", "声明该参数可被哪些页面、任务或告警调用。"),
	}
	return []PlatformVariableKindSchema{
		{
			Kind:         "metric_query",
			Label:        "Prometheus 查询",
			Description:  "执行 PromQL 并把 Prometheus 样本转换成平台参数样本。",
			SourceTypes:  []string{"promql", "transform"},
			RuntimeTypes: []string{"promql", "job_monitoring", "node_health"},
			Required:     []string{"config.query"},
			Fields: append(copyFieldSchemas(common),
				blockingField("config.query", "PromQL", "source", "string", "用于获取原始样本的 PromQL。"),
				diagnosticField("config.identity", "身份提取", "extract", "object", "作业监控查询使用 identity 声明如何提取对象身份。", "runtime_type=job_monitoring", "subject_type=job"),
				diagnosticField("config.extract_rule.subject_key", "对象主键", "extract", "template", "从 labels/value 中提取对象主键。", "runtime_type=promql", "availability.scope=subject"),
				diagnosticField("config.extract_rule.value", "取值", "extract", "template", "从样本中提取参数值。", "runtime_type=promql", "availability.scope=subject"),
				PlatformVariableFieldSchema{Key: "config.extract_rule.labels", Label: "维度映射", Section: "extract", ValueType: "object", Description: "声明需要保留的 label 或派生维度。"},
				PlatformVariableFieldSchema{Key: "config.extract_rule.filters", Label: "过滤规则", Section: "extract", ValueType: "array", Description: "声明样本过滤条件。"},
			),
		},
		{
			Kind:         "object_identity",
			Label:        "对象身份",
			Description:  "声明对象的稳定身份字段，例如 job.id。",
			SourceTypes:  []string{"transform"},
			RuntimeTypes: []string{"job_monitoring", "transform"},
			Required:     []string{"config.field"},
			Fields: append(copyFieldSchemas(common),
				blockingField("config.field", "字段", "extract", "string", "对象身份写入的字段名。"),
				diagnosticField("config.generated_by", "生成来源", "source", "object", "说明身份由哪些查询或规则生成。"),
			),
		},
		{
			Kind:         "object_field",
			Label:        "对象字段",
			Description:  "声明对象上的普通字段，例如 CPU、内存、节点、状态。",
			SourceTypes:  []string{"transform"},
			RuntimeTypes: []string{"job_monitoring", "node_health", "transform"},
			Required:     []string{"config.field"},
			Fields: append(copyFieldSchemas(common),
				blockingField("config.field", "字段", "extract", "string", "对象字段名。"),
				diagnosticField("config.generated_by", "生成来源", "source", "object", "说明字段由哪些查询、动作或转换生成。", "runtime_type=job_monitoring"),
				PlatformVariableFieldSchema{Key: "config.formatter", Label: "格式化", Section: "call", ValueType: "string", Description: "字段展示格式。"},
			),
		},
		{
			Kind:         "derived",
			Label:        "派生参数",
			Description:  "基于已有平台参数计算新参数。",
			SourceTypes:  []string{"transform"},
			RuntimeTypes: []string{"transform", "job_monitoring", "node_health"},
			Required:     []string{},
			Fields: append(copyFieldSchemas(common),
				diagnosticField("config.inputs", "输入参数", "source", "array", "声明计算所需的输入变量。", "runtime_type=transform"),
				diagnosticField("config.transform_rule", "转换规则", "source", "object", "声明表达式、分组、规则或状态映射。", "runtime_type=transform"),
			),
		},
		{
			Kind:         "aggregation_rule",
			Label:        "聚合规则",
			Description:  "把查询样本聚合到对象字段或其他平台参数。",
			SourceTypes:  []string{"transform"},
			RuntimeTypes: []string{"job_monitoring"},
			Required:     []string{"config.kind", "config.actions"},
			Fields: append(copyFieldSchemas(common),
				blockingField("config.kind", "Kind", "source", "string", "关联 metric_query 和 aggregation_rule 的处理类型。"),
				blockingField("config.actions", "聚合动作", "source", "array", "声明样本如何写入对象字段或目标变量。"),
			),
		},
	}
}

func blockingField(key string, label string, section string, valueType string, description string) PlatformVariableFieldSchema {
	return PlatformVariableFieldSchema{Key: key, Label: label, Section: section, Required: true, ValidationLevel: "blocking", ValueType: valueType, Description: description}
}

func diagnosticField(key string, label string, section string, valueType string, description string, appliesTo ...string) PlatformVariableFieldSchema {
	return PlatformVariableFieldSchema{Key: key, Label: label, Section: section, Required: true, ValidationLevel: "diagnostic", ValueType: valueType, Description: description, AppliesTo: appliesTo}
}

func copyFieldSchemas(items []PlatformVariableFieldSchema) []PlatformVariableFieldSchema {
	result := make([]PlatformVariableFieldSchema, len(items))
	copy(result, items)
	return result
}
