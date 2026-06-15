package api

type JobMonitoringColumn struct {
	Key              string                         `json:"key"`
	VariableKey      string                         `json:"variable_key,omitempty"`
	Title            string                         `json:"title"`
	Enabled          bool                           `json:"enabled"`
	Formatter        string                         `json:"formatter,omitempty"`
	ValueType        string                         `json:"value_type,omitempty"`
	Unit             string                         `json:"unit,omitempty"`
	Width            int                            `json:"width,omitempty"`
	MinWidth         int                            `json:"min_width,omitempty"`
	Fixed            string                         `json:"fixed,omitempty"`
	Sortable         bool                           `json:"sortable"`
	SortKey          string                         `json:"sort_key,omitempty"`
	TooltipTemplate  string                         `json:"tooltip_template,omitempty"`
	TooltipVariables []JobMonitoringTooltipVariable `json:"tooltip_variables,omitempty"`
}

type JobMonitoringTooltipVariable struct {
	Name   string `json:"name"`
	Title  string `json:"title,omitempty"`
	Source string `json:"source"`
	Format string `json:"format,omitempty"`
	Join   string `json:"join,omitempty"`
}

type JobMonitoringQuery struct {
	Kind        string                      `json:"kind"`
	VariableKey string                      `json:"variable_key,omitempty"`
	Title       string                      `json:"title"`
	Query       string                      `json:"query"`
	Enabled     bool                        `json:"enabled"`
	Description string                      `json:"description,omitempty"`
	Identity    JobMonitoringIdentityConfig `json:"identity,omitempty"`
}

type JobMonitoringExecutionPlan struct {
	SubjectType      string                   `json:"subject_type"`
	IdentityVariable string                   `json:"identity_variable"`
	Merge            JobMonitoringMergeConfig `json:"merge"`
	Queries          []JobMonitoringPlanQuery `json:"queries"`
}

type JobMonitoringMergeConfig struct {
	Strategy string `json:"strategy"`
}

type JobMonitoringPlanQuery struct {
	VariableKey string `json:"variable_key"`
	Required    bool   `json:"required"`
	Enabled     bool   `json:"enabled"`
	Order       int    `json:"order"`
}

type JobMonitoringIdentityRule struct {
	TargetVariable string                           `json:"target_variable"`
	TargetField    string                           `json:"target_field"`
	Inputs         []JobMonitoringIdentityRuleInput `json:"inputs"`
}

type JobMonitoringIdentityRuleInput struct {
	VariableKey     string   `json:"variable_key"`
	ValueFrom       string   `json:"value_from"`
	LabelCandidates []string `json:"label_candidates"`
}

type JobMonitoringIdentityConfig struct {
	TargetVariable string   `json:"target_variable,omitempty"`
	SubjectType    string   `json:"subject_type,omitempty"`
	ValueFrom      string   `json:"value_from,omitempty"`
	Labels         []string `json:"labels,omitempty"`
}

type JobMonitoringDerivedField struct {
	Key          string                     `json:"key"`
	VariableKey  string                     `json:"variable_key,omitempty"`
	Title        string                     `json:"title,omitempty"`
	Type         string                     `json:"type"`
	Expression   string                     `json:"expression,omitempty"`
	Template     string                     `json:"template,omitempty"`
	DefaultValue string                     `json:"default_value,omitempty"`
	Rules        []JobMonitoringDerivedRule `json:"rules,omitempty"`
}

type JobMonitoringDerivedRule struct {
	Field      string                          `json:"field,omitempty"`
	Operator   string                          `json:"operator,omitempty"`
	Value      string                          `json:"value,omitempty"`
	Result     string                          `json:"result,omitempty"`
	Template   string                          `json:"template,omitempty"`
	Skip       bool                            `json:"skip,omitempty"`
	Conditions []JobMonitoringDerivedCondition `json:"conditions,omitempty"`
}

type JobMonitoringDerivedCondition struct {
	Field    string `json:"field,omitempty"`
	Operator string `json:"operator,omitempty"`
	Value    string `json:"value,omitempty"`
}

type JobMonitoringAggregationRule struct {
	Kind          string                           `json:"kind"`
	VariableKey   string                           `json:"variable_key,omitempty"`
	InputVariable string                           `json:"input_variable,omitempty"`
	Title         string                           `json:"title,omitempty"`
	Description   string                           `json:"description,omitempty"`
	Actions       []JobMonitoringAggregationAction `json:"actions,omitempty"`
}

type JobMonitoringFinalizeRule struct {
	TargetVariable string `json:"target_variable"`
	SourceField    string `json:"source_field"`
	SkipEmpty      bool   `json:"skip_empty"`
}

type JobMonitoringDeviceMapping struct {
	Key                 string                         `json:"key"`
	IdentityLabel       string                         `json:"identity_label"`
	IndexSource         JobMonitoringDeviceValueSource `json:"index_source"`
	UtilizationSource   JobMonitoringDeviceValueSource `json:"utilization_source"`
	FallbackIndexLabels []string                       `json:"fallback_index_labels,omitempty"`
}

type JobMonitoringDeviceValueSource struct {
	SupportQuery  string `json:"support_query"`
	IdentityLabel string `json:"identity_label"`
	ValueLabel    string `json:"value_label,omitempty"`
}

type JobMonitoringSupportQuery struct {
	Kind        string            `json:"kind"`
	VariableKey string            `json:"variable_key,omitempty"`
	Title       string            `json:"title,omitempty"`
	Query       string            `json:"query"`
	Labels      map[string]string `json:"labels,omitempty"`
	Enabled     bool              `json:"enabled"`
}

type JobMonitoringTopConfig struct {
	Key          string `json:"key"`
	Title        string `json:"title,omitempty"`
	SortBy       string `json:"sort_by"`
	Formatter    string `json:"formatter,omitempty"`
	MetricTitle  string `json:"metric_title,omitempty"`
	Limit        int    `json:"limit"`
	PositiveOnly bool   `json:"positive_only"`
	Enabled      bool   `json:"enabled"`
}

type JobMonitoringRecordConfig struct {
	IDField string                     `json:"id_field"`
	Labels  []JobMonitoringRecordLabel `json:"labels"`
}

type JobMonitoringRecordLabel struct {
	Key   string `json:"key"`
	Field string `json:"field"`
}

type JobMonitoringNodeRelationConfig struct {
	SourceVariable string   `json:"source_variable"`
	SourceField    string   `json:"source_field"`
	FallbackFields []string `json:"fallback_fields"`
	MatchFields    []string `json:"match_fields"`
	Normalizers    []string `json:"normalizers"`
}

type JobMonitoringSummaryConfig struct {
	Key         string `json:"key"`
	VariableKey string `json:"variable_key,omitempty"`
	Title       string `json:"title,omitempty"`
	Target      string `json:"target"`
	Op          string `json:"op"`
	Field       string `json:"field,omitempty"`
	Value       string `json:"value,omitempty"`
	Formatter   string `json:"formatter,omitempty"`
	Unit        string `json:"unit,omitempty"`
	ValueType   string `json:"value_type,omitempty"`
	Emphasis    string `json:"emphasis,omitempty"`
	Enabled     bool   `json:"enabled"`
}

type JobMonitoringSortOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type JobMonitoringValueLabel struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Type  string `json:"type,omitempty"`
}

type JobMonitoringFieldDefinition struct {
	Key              string                         `json:"key"`
	VariableKey      string                         `json:"variable_key,omitempty"`
	Title            string                         `json:"title,omitempty"`
	Field            string                         `json:"field"`
	Enabled          bool                           `json:"enabled"`
	ValueType        string                         `json:"value_type,omitempty"`
	Formatter        string                         `json:"formatter,omitempty"`
	Unit             string                         `json:"unit,omitempty"`
	StorageKind      string                         `json:"storage_kind,omitempty"`
	Collection       bool                           `json:"collection,omitempty"`
	SortExpression   string                         `json:"sort_expression,omitempty"`
	SortField        string                         `json:"sort_field,omitempty"`
	FallbackFields   []string                       `json:"fallback_fields,omitempty"`
	Width            int                            `json:"width,omitempty"`
	MinWidth         int                            `json:"min_width,omitempty"`
	Fixed            string                         `json:"fixed,omitempty"`
	Sortable         bool                           `json:"sortable"`
	SortKey          string                         `json:"sort_key,omitempty"`
	TooltipTemplate  string                         `json:"tooltip_template,omitempty"`
	TooltipVariables []JobMonitoringTooltipVariable `json:"tooltip_variables,omitempty"`
}

type JobMonitoringAggregationAction struct {
	Op                string   `json:"op"`
	Target            string   `json:"target,omitempty"`
	TargetVariable    string   `json:"target_variable,omitempty"`
	Label             string   `json:"label,omitempty"`
	Labels            []string `json:"labels,omitempty"`
	Value             string   `json:"value,omitempty"`
	Operator          string   `json:"operator,omitempty"`
	IgnoreValues      []string `json:"ignore_values,omitempty"`
	DeviceMapping     string   `json:"device_mapping,omitempty"`
	RequireValidState bool     `json:"require_valid_state,omitempty"`
}

type JobMonitoringViewConfig struct {
	IdleCPUUsagePercent       float64                         `json:"idle_cpu_usage_percent"`
	IdleGPUUsagePercent       float64                         `json:"idle_gpu_usage_percent"`
	OverloadedCPUUsagePercent float64                         `json:"overloaded_cpu_usage_percent"`
	ShowUnboundedMemory       bool                            `json:"show_unbounded_memory"`
	AttentionFilter           JobMonitoringAttentionFilter    `json:"attention_filter"`
	ExecutionPlan             JobMonitoringExecutionPlan      `json:"execution_plan"`
	IdentityRules             []JobMonitoringIdentityRule     `json:"identity_rules"`
	Columns                   []JobMonitoringColumn           `json:"columns"`
	Fields                    []JobMonitoringFieldDefinition  `json:"fields"`
	Queries                   []JobMonitoringQuery            `json:"queries"`
	DerivedFields             []JobMonitoringDerivedField     `json:"derived_fields"`
	AggregationRules          []JobMonitoringAggregationRule  `json:"aggregation_rules"`
	FinalizeRules             []JobMonitoringFinalizeRule     `json:"finalize_rules"`
	DeviceMappings            []JobMonitoringDeviceMapping    `json:"device_mappings"`
	SupportQueries            []JobMonitoringSupportQuery     `json:"support_queries"`
	TopConfigs                []JobMonitoringTopConfig        `json:"top_configs"`
	Record                    JobMonitoringRecordConfig       `json:"record"`
	NodeRelation              JobMonitoringNodeRelationConfig `json:"node_relation"`
	NodeDetail                JobMonitoringNodeDetailConfig   `json:"node_detail"`
	GPUDetail                 JobMonitoringNodeDetailConfig   `json:"gpu_detail"`
	SummaryConfigs            []JobMonitoringSummaryConfig    `json:"summary_configs"`
	SortOptions               []JobMonitoringSortOption       `json:"sort_options"`
	HealthLabels              []JobMonitoringValueLabel       `json:"health_labels"`
	AllocationAccuracyLabels  []JobMonitoringValueLabel       `json:"allocation_accuracy_labels"`
	ValidJobStates            []string                        `json:"valid_job_states"`
}

type JobMonitoringAttentionFilter struct {
	Key          string   `json:"key,omitempty"`
	Label        string   `json:"label,omitempty"`
	StateGroups  []string `json:"state_groups,omitempty"`
	States       []string `json:"states,omitempty"`
	HealthValues []string `json:"health_values,omitempty"`
}

type JobMonitoringNodeDetailConfig struct {
	Enabled         bool                            `json:"enabled"`
	Title           string                          `json:"title,omitempty"`
	CacheEnabled    bool                            `json:"cache_enabled"`
	CacheTTLSeconds int                             `json:"cache_ttl_seconds,omitempty"`
	NodeLabel       string                          `json:"node_label,omitempty"`
	InstanceLabel   string                          `json:"instance_label,omitempty"`
	Queries         []JobMonitoringNodeDetailQuery  `json:"queries,omitempty"`
	DerivedFields   []JobMonitoringNodeDetailField  `json:"derived_fields,omitempty"`
	Columns         []JobMonitoringNodeDetailColumn `json:"columns,omitempty"`
}

type JobMonitoringNodeDetailQuery struct {
	Key                string `json:"key"`
	Title              string `json:"title,omitempty"`
	Type               string `json:"type,omitempty"`
	Unit               string `json:"unit,omitempty"`
	Query              string `json:"query"`
	NodeLabel          string `json:"node_label,omitempty"`
	InstanceLabel      string `json:"instance_label,omitempty"`
	ValueLabel         string `json:"value_label,omitempty"`
	CacheMode          string `json:"cache_mode,omitempty"`
	CacheVariableKey   string `json:"cache_variable_key,omitempty"`
	CacheMaxAgeSeconds int    `json:"cache_max_age_seconds,omitempty"`
}

type JobMonitoringNodeDetailField struct {
	Key        string `json:"key"`
	Title      string `json:"title,omitempty"`
	Type       string `json:"type,omitempty"`
	Unit       string `json:"unit,omitempty"`
	Expression string `json:"expression,omitempty"`
}

type JobMonitoringNodeDetailColumn struct {
	Key      string `json:"key"`
	Title    string `json:"title,omitempty"`
	Type     string `json:"type,omitempty"`
	Unit     string `json:"unit,omitempty"`
	Width    int    `json:"width,omitempty"`
	MinWidth int    `json:"min_width,omitempty"`
}
