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

type NodeType struct {
	Type        string        `json:"type"`
	Title       string        `json:"title"`
	Category    string        `json:"category"`
	Description string        `json:"description"`
	Inputs      []string      `json:"inputs"`
	Outputs     []string      `json:"outputs"`
	Routes      []string      `json:"routes"`
	Config      []ConfigField `json:"config_schema"`
	Trigger     bool          `json:"trigger"`
	Waitable    bool          `json:"waitable"`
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
	"manual_trigger", "job_health_trigger", "load_job_context", "resolve_user_email",
	"http_request", "condition", "render_template", "send_notification", "delay", "end",
}

func BuiltinRegistry() *Registry {
	return NewRegistry([]NodeType{
		{Type: "manual_trigger", Title: "手动触发", Category: "trigger", Description: "由管理员或测试请求启动流程。", Outputs: []string{"input", "actor"}, Routes: []string{"success", "failure"}, Trigger: true},
		{Type: "job_health_trigger", Title: "作业健康触发", Category: "trigger", Description: "作业超额、持续空闲或健康状态变化时启动。", Outputs: []string{"job", "cluster", "health"}, Routes: []string{"success", "failure"}, Trigger: true, Config: []ConfigField{
			{Key: "conditions", Title: "触发条件", Type: "multi_select", Required: true, Options: []string{"idle", "overrun", "unhealthy"}},
		}},
		{Type: "load_job_context", Title: "加载作业上下文", Category: "data", Description: "加载作业、用户和集群信息。", Inputs: []string{"job_id", "cluster_id"}, Outputs: []string{"job", "user", "cluster"}, Routes: []string{"success", "not_found", "failure"}, Config: []ConfigField{
			{Key: "job_id", Title: "作业 ID", Type: "expression", Required: true},
			{Key: "cluster_id", Title: "集群 ID", Type: "expression", Required: true},
		}},
		{Type: "resolve_user_email", Title: "获取用户邮箱", Category: "integration", Description: "从本地映射或受控 Connector 获取邮箱。", Inputs: []string{"username"}, Outputs: []string{"username", "email", "source"}, Routes: []string{"success", "not_found", "failure"}, Config: []ConfigField{
			{Key: "source", Title: "邮箱来源", Type: "select", Required: true, Default: "local_mapping", Options: []string{"local_mapping", "connector"}},
			{Key: "username", Title: "用户名", Type: "expression", Required: true},
			{Key: "connector", Title: "Connector", Type: "connector"},
		}},
		{Type: "http_request", Title: "调用外部接口", Category: "integration", Description: "通过受控 Connector 调用外部 HTTP 接口。", Inputs: []string{"context"}, Outputs: []string{"status_code", "headers", "body"}, Routes: []string{"success", "failure"}, Waitable: true, Config: []ConfigField{
			{Key: "connector", Title: "Connector", Type: "connector", Required: true},
			{Key: "operation", Title: "操作", Type: "text", Required: true},
			{Key: "timeout_seconds", Title: "超时秒数", Type: "number", Default: 10},
		}},
		{Type: "condition", Title: "条件判断", Category: "control", Description: "使用受控表达式选择 true 或 false 分支。", Inputs: []string{"context"}, Routes: []string{"true", "false", "failure"}, Config: []ConfigField{
			{Key: "expression", Title: "条件表达式", Type: "expression", Required: true},
		}},
		{Type: "render_template", Title: "渲染模板", Category: "transform", Description: "将上下文渲染为邮件或通知内容。", Inputs: []string{"context"}, Outputs: []string{"subject", "content"}, Routes: []string{"success", "failure"}, Config: []ConfigField{
			{Key: "subject_template", Title: "标题模板", Type: "template", Required: true},
			{Key: "content_template", Title: "内容模板", Type: "textarea", Required: true},
		}},
		{Type: "send_notification", Title: "发送通知", Category: "action", Description: "复用平台已有邮件、Webhook 或站内信通道。", Inputs: []string{"recipient", "subject", "content"}, Outputs: []string{"delivery_id", "status"}, Routes: []string{"success", "failure"}, Config: []ConfigField{
			{Key: "channel_key", Title: "通知通道", Type: "notification_channel", Required: true},
			{Key: "recipient", Title: "接收人", Type: "expression", Required: true},
			{Key: "subject", Title: "通知标题", Type: "expression", Required: true},
			{Key: "content", Title: "通知正文", Type: "expression", Required: true},
		}},
		{Type: "delay", Title: "等待", Category: "control", Description: "持久化等待指定时长，不占用请求或 goroutine。", Routes: []string{"success", "failure"}, Waitable: true, Config: []ConfigField{
			{Key: "seconds", Title: "等待秒数", Type: "number", Required: true},
		}},
		{Type: "end", Title: "结束", Category: "control", Description: "以成功、忽略或失败状态结束流程。", Inputs: []string{"context"}, Config: []ConfigField{
			{Key: "status", Title: "结束状态", Type: "select", Required: true, Default: "succeeded", Options: []string{"succeeded", "skipped", "failed"}},
		}},
	})
}
