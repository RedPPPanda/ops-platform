package automation

type ConfigField struct {
	Key         string   `json:"key"`
	Title       string   `json:"title"`
	Type        string   `json:"type"`
	Required    bool     `json:"required"`
	Default     any      `json:"default,omitempty"`
	Options     []string `json:"options,omitempty"`
	Description string   `json:"description,omitempty"`
}

type OutputField struct {
	Path        string `json:"path"`
	Label       string `json:"label"`
	Type        string `json:"type"`
	Example     any    `json:"example,omitempty"`
	Description string `json:"description,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
	Optional    bool   `json:"optional,omitempty"`
}

type NodeType struct {
	Type           string        `json:"type"`
	Title          string        `json:"title"`
	Category       string        `json:"category"`
	Description    string        `json:"description"`
	Inputs         []string      `json:"inputs"`
	Outputs        []string      `json:"outputs"`
	OutputSchema   []OutputField `json:"output_schema"`
	Routes         []string      `json:"routes"`
	Config         []ConfigField `json:"config_schema"`
	Trigger        bool          `json:"trigger"`
	Waitable       bool          `json:"waitable"`
	DynamicOutputs bool          `json:"dynamic_outputs,omitempty"`
}

type Registry struct {
	types map[string]NodeType
}

func NewRegistry(types []NodeType) *Registry {
	registry := &Registry{types: make(map[string]NodeType, len(types))}
	for _, item := range types {
		if item.Type != "" {
			registry.types[item.Type] = item
		}
	}
	return registry
}

func (registry *Registry) Find(nodeType string) (NodeType, bool) {
	item, ok := registry.types[nodeType]
	return item, ok
}

func (registry *Registry) List() []NodeType {
	result := make([]NodeType, 0, len(registry.types))
	for _, nodeType := range builtinNodeTypeOrder {
		if item, ok := registry.types[nodeType]; ok {
			result = append(result, item)
		}
	}
	return result
}

var builtinNodeTypeOrder = []string{
	"manual_trigger", "job_health_trigger", "load_job_context", "render_resource_chart", "resolve_user_email",
	"http_request", "condition", "render_template", "send_notification", "delay", "end",
}

func BuiltinRegistry() *Registry {
	return NewRegistry([]NodeType{
		{Type: "manual_trigger", Title: "手动触发", Category: "trigger", Description: "由管理员或测试请求启动流程。", Outputs: []string{"input"}, DynamicOutputs: true, Routes: []string{"success", "failure"}, Trigger: true},
		{Type: "job_health_trigger", Title: "作业健康触发", Category: "trigger", Description: "作业超额、持续空闲或健康状态变化时启动。", Outputs: []string{"job_id", "cluster_id", "health"}, OutputSchema: []OutputField{
			{Path: "job_id", Label: "作业 ID", Type: "string", Example: "192849", Description: "调度系统中的作业编号"},
			{Path: "cluster_id", Label: "集群 ID", Type: "number", Example: 2},
			{Path: "alert_rule_key", Label: "告警规则标识", Type: "string", Example: "job-health-idle-window-ratio"},
			{Path: "from_health", Label: "原健康状态", Type: "string", Example: "normal"},
			{Path: "to_health", Label: "当前健康状态", Type: "string", Example: "idle"},
			{Path: "reason", Label: "触发原因", Type: "string", Example: "持续低利用率"},
			{Path: "message", Label: "事件说明", Type: "string", Example: "作业健康状态变化"},
			{Path: "observed_at", Label: "发现时间", Type: "datetime", Example: "2026-07-29 10:30:00"},
		}, Routes: []string{"success", "failure"}, Trigger: true, Config: []ConfigField{
			{Key: "alert_rule_keys", Title: "告警规则", Type: "multi_select", Required: true, Options: []string{"job-health-idle-window-ratio", "job-health-overloaded-sustained"}},
		}},
		{Type: "load_job_context", Title: "加载作业上下文", Category: "data", Description: "加载作业、用户和集群信息。", Inputs: []string{"job_id", "cluster_id"}, Outputs: []string{"job", "user", "cluster", "notice_title", "notice_summary", "notice_reason", "resource_usage"}, OutputSchema: []OutputField{
			{Path: "job.job_id", Label: "作业 ID", Type: "string", Example: "192849"},
			{Path: "job.job_name", Label: "作业名称", Type: "string", Example: "vasp-chain"},
			{Path: "job.state", Label: "作业状态", Type: "string", Example: "RUNNING"},
			{Path: "job.health", Label: "健康状态", Type: "string", Example: "idle"},
			{Path: "job.health_message", Label: "健康说明", Type: "string", Example: "最近 60 分钟持续低利用率"},
			{Path: "job.partition", Label: "分区", Type: "string", Example: "compute"},
			{Path: "job.workdir", Label: "工作路径", Type: "string", Example: "/home/user/project", Optional: true},
			{Path: "job.elapsed_seconds", Label: "运行秒数", Type: "number", Example: 66900, Optional: true},
			{Path: "user", Label: "所属用户", Type: "string", Example: "ops"},
			{Path: "cluster.name", Label: "集群名称", Type: "string", Example: "计算集群"},
			{Path: "cluster.code", Label: "集群标识", Type: "string", Example: "cluster-a"},
			{Path: "notice_title", Label: "用户通知标题", Type: "string", Example: "计算资源持续低利用"},
			{Path: "notice_summary", Label: "用户通知说明", Type: "string", Example: "该作业近期有较长时间未充分使用已申请的计算资源"},
			{Path: "notice_reason", Label: "通知原因", Type: "string", Example: "过去 6 小时内，该作业有较长时间的 CPU 利用率偏低"},
			{Path: "resource_usage", Label: "过去 6 小时资源使用", Type: "string", Example: "申请 CPU：10 个核心；平均使用：0.9 个核心"},
		}, Routes: []string{"success", "not_found", "failure"}, Config: []ConfigField{
			{Key: "job_id", Title: "作业 ID", Type: "expression", Required: true},
			{Key: "cluster_id", Title: "集群 ID", Type: "expression", Required: true},
		}},
		{Type: "render_resource_chart", Title: "生成资源曲线", Category: "transform", Description: "按告警判断窗口生成可内嵌邮件的 PNG 资源曲线。", Inputs: []string{"job_id", "cluster_id", "alert_rule_key", "observed_at"}, Outputs: []string{"data_base64", "content_id", "filename", "window_label", "sample_count"}, OutputSchema: []OutputField{
			{Path: "content_id", Label: "图片内容 ID", Type: "string", Example: "job-resource-chart"},
			{Path: "window_label", Label: "统计窗口", Type: "string", Example: "最近 6 小时"},
			{Path: "sample_count", Label: "采样点数", Type: "number", Example: 60},
		}, Routes: []string{"success", "failure"}, Config: []ConfigField{
			{Key: "job_id", Title: "作业 ID", Type: "expression", Required: true},
			{Key: "cluster_id", Title: "集群 ID", Type: "expression", Required: true},
			{Key: "alert_rule_key", Title: "告警规则", Type: "expression", Required: true},
			{Key: "observed_at", Title: "告警发生时间", Type: "expression", Required: false, Description: "以告警发生时间为曲线窗口终点；留空时使用当前时间。"},
		}},
		{Type: "resolve_user_email", Title: "获取用户邮箱", Category: "integration", Description: "从本地映射或受控 Connector 获取邮箱。", Inputs: []string{"username"}, Outputs: []string{"username", "email", "source"}, OutputSchema: []OutputField{
			{Path: "username", Label: "用户名", Type: "string", Example: "ops"},
			{Path: "email", Label: "邮箱地址", Type: "string", Example: "ops@example.com", Sensitive: true},
			{Path: "source", Label: "邮箱来源", Type: "string", Example: "local_mapping"},
		}, Routes: []string{"success", "not_found", "failure"}, Config: []ConfigField{
			{Key: "source", Title: "邮箱来源", Type: "select", Required: true, Default: "local_mapping", Options: []string{"local_mapping", "connector"}},
			{Key: "username", Title: "用户名", Type: "expression", Required: true},
			{Key: "connector", Title: "邮箱查询连接器", Type: "connector"},
		}},
		{Type: "http_request", Title: "调用外部接口", Category: "integration", Description: "通过受控 Connector 调用外部 HTTP 接口。", Inputs: []string{"context"}, Outputs: []string{"status_code", "headers", "body"}, DynamicOutputs: true, Routes: []string{"success", "not_found", "failure"}, Waitable: true, Config: []ConfigField{
			{Key: "connector", Title: "Connector", Type: "connector", Required: true},
			{Key: "operation", Title: "操作", Type: "text", Required: true},
			{Key: "request_body", Title: "请求内容", Type: "textarea", Required: true, Description: "支持使用上游节点变量生成 JSON 请求内容。"},
			{Key: "success_field", Title: "业务成功字段", Type: "text", Description: "可选；例如 success。字段值为 false 时走未找到分支。"},
			{Key: "timeout_seconds", Title: "超时秒数", Type: "number", Default: 10},
		}},
		{Type: "condition", Title: "条件判断", Category: "control", Description: "使用受控表达式选择 true 或 false 分支。", Inputs: []string{"context"}, Outputs: []string{"matched"}, OutputSchema: []OutputField{{Path: "matched", Label: "判断结果", Type: "boolean", Example: true}}, Routes: []string{"true", "false", "failure"}, Config: []ConfigField{
			{Key: "expression", Title: "条件表达式", Type: "expression", Required: true},
		}},
		{Type: "render_template", Title: "渲染模板", Category: "transform", Description: "将上下文渲染为邮件或通知内容。", Inputs: []string{"context"}, Outputs: []string{"subject", "content"}, OutputSchema: []OutputField{
			{Path: "subject", Label: "通知标题", Type: "string", Example: "作业资源使用提醒"},
			{Path: "content", Label: "通知正文", Type: "string", Example: "请及时检查作业资源使用情况"},
		}, Routes: []string{"success", "failure"}, Config: []ConfigField{
			{Key: "subject_template", Title: "标题模板", Type: "template", Required: true},
			{Key: "content_template", Title: "内容模板", Type: "textarea", Required: true},
			{Key: "escape_html", Title: "转义 HTML 变量", Type: "boolean", Default: false},
		}},
		{Type: "send_notification", Title: "发送通知", Category: "action", Description: "复用平台已有邮件、Webhook 或站内信通道。", Inputs: []string{"recipient", "subject", "content"}, Outputs: []string{"delivery_id", "status"}, OutputSchema: []OutputField{
			{Path: "delivery_id", Label: "投递记录 ID", Type: "number", Example: 3210},
			{Path: "status", Label: "投递状态", Type: "string", Example: "success"},
		}, Routes: []string{"success", "failure"}, Config: []ConfigField{
			{Key: "channel_key", Title: "通知通道", Type: "notification_channel", Required: true},
			{Key: "recipient", Title: "接收人", Type: "expression", Required: true},
			{Key: "subject", Title: "通知标题", Type: "expression", Required: true},
			{Key: "content", Title: "通知正文", Type: "expression", Required: true},
			{Key: "content_type", Title: "正文类型", Type: "select", Default: "text/plain; charset=UTF-8", Options: []string{"text/plain; charset=UTF-8", "text/html; charset=UTF-8"}},
			{Key: "inline_image_data", Title: "内嵌图片数据", Type: "expression"},
			{Key: "inline_image_cid", Title: "内嵌图片 CID", Type: "text"},
			{Key: "inline_image_filename", Title: "内嵌图片文件名", Type: "text"},
			{Key: "delivery_policy", Title: "重复发送策略", Type: "select", Required: true, Default: "each_run", Options: []string{"each_run", "once_per_key", "once_per_interval"}},
			{Key: "deduplication_key", Title: "通知去重标识", Type: "expression"},
			{Key: "repeat_interval_seconds", Title: "重复发送间隔（秒）", Type: "number", Default: 604800},
			{Key: "aggregation_enabled", Title: "延迟汇总", Type: "select", Default: "false", Options: []string{"false", "true"}, Description: "开启后按收件人收集多个通知，静默窗口结束后发送一封汇总邮件。"},
			{Key: "aggregation_group_key", Title: "汇总分组标识", Type: "expression", Description: "留空时按收件人分组；可用变量将不同通知进一步隔离。"},
			{Key: "aggregation_delay_seconds", Title: "静默等待（秒）", Type: "number", Default: 600, Description: "收到新消息后重新等待的时长，默认 600 秒。"},
			{Key: "aggregation_max_wait_cycles", Title: "最多等待次数", Type: "number", Default: 6, Description: "包含首次等待；达到上限后不再延后，默认 6 次（最长 1 小时）。"},
			{Key: "aggregation_item_template", Title: "汇总条目模板", Type: "textarea", Description: "可选。用于汇总邮件的每条任务内容；留空则使用原通知正文。"},
			{Key: "aggregation_include_inline_images", Title: "保留内嵌图片", Type: "select", Default: "true", Options: []string{"true", "false"}, Description: "保留每个任务正文中引用的曲线等内嵌图片，并为每个任务生成独立图片标识。"},
		}},
		{Type: "delay", Title: "等待", Category: "control", Description: "持久化等待指定时长，不占用请求或 goroutine。", Routes: []string{"success", "failure"}, Waitable: true, Config: []ConfigField{
			{Key: "seconds", Title: "等待秒数", Type: "number", Required: true},
		}},
		{Type: "end", Title: "结束", Category: "control", Description: "以成功、忽略或失败状态结束流程。", Inputs: []string{"context"}, Config: []ConfigField{
			{Key: "status", Title: "结束状态", Type: "select", Required: true, Default: "succeeded", Options: []string{"succeeded", "skipped", "failed"}},
		}},
	})
}
