package services

import "strings"

type RoleDefinition struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"display_name"`
	Description string   `json:"description"`
	BuiltIn     bool     `json:"built_in"`
	Permissions []string `json:"permissions"`
}

type CapabilityPolicy struct {
	Key     string `json:"key"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Reason  string `json:"reason"`
}

var roleDefinitions = map[string]RoleDefinition{
	"admin": {
		Name:        "admin",
		DisplayName: "系统管理员",
		Description: "可查看平台配置、用户、审计与只读运维数据。",
		BuiltIn:     true,
		Permissions: []string{
			"system_read_*",
			"system_config_read_*",
			"system_config_write_*",
			"system_task_*",
			"ui_navigation_read",
			"user_*",
			"user_login_audit_*",
			"role_*",
			"audit_read_*",
			"asset_*",
			"datasource_*",
			"monitoring_read_*",
			"metric_profile_*",
			"platform_variable_*",
			"job_read_*",
			"analysis_read_*",
			"alert_rule_*",
			"alert_event_*",
			"alert_notification_*",
			"automation_*",
			"message_*",
			"alert_read_*",
		},
	},
	"operator": {
		Name:        "operator",
		DisplayName: "运维",
		Description: "可查看资产、作业和告警，不具备命令执行能力。",
		BuiltIn:     true,
		Permissions: []string{
			"system_read_*",
			"system_config_read_*",
			"system_task_read",
			"ui_navigation_read",
			"user_login_audit_read",
			"asset_read_*",
			"datasource_read_*",
			"datasource_write_check",
			"datasource_write_sync",
			"datasource_write_discover",
			"monitoring_read_*",
			"metric_profile_read_*",
			"platform_variable_read_*",
			"job_read_*",
			"analysis_read_*",
			"alert_rule_read_*",
			"alert_event_read_*",
			"alert_notification_read_*",
			"automation_read_*",
			"message_read_*",
			"message_write_all",
			"alert_read_*",
		},
	},
	"user": {
		Name:        "user",
		DisplayName: "用户",
		Description: "面向普通用户的只读查询角色，可用于代入用户名调用查询接口。",
		BuiltIn:     true,
		Permissions: []string{
			"system_read_self",
			"job_read_self",
			"message_read_self",
			"message_write_self",
		},
	},
	"readonly": {
		Name:        "readonly",
		DisplayName: "只读用户",
		Description: "仅可查看基础平台状态。",
		BuiltIn:     true,
		Permissions: []string{
			"system_read_self",
			"message_read_self",
			"message_write_self",
		},
	},
}

func RoleDefinitions() []RoleDefinition {
	roles := []RoleDefinition{
		roleDefinitions["admin"],
		roleDefinitions["operator"],
		roleDefinitions["user"],
		roleDefinitions["readonly"],
	}
	return roles
}

func PermissionsForRole(role string) []string {
	definition, ok := roleDefinitions[role]
	if !ok {
		return roleDefinitions["readonly"].Permissions
	}
	return definition.Permissions
}

func CanLoginToPortal(role string, portal string) bool {
	switch portal {
	case "admin":
		return role == "admin" || role == "operator"
	case "user":
		return role == "user" || role == "readonly"
	default:
		return false
	}
}

func HasPermission(role string, permission string) bool {
	return HasAnyPermission(PermissionsForRole(role), permission)
}

func HasAnyPermission(grants []string, permission string) bool {
	for _, grant := range grants {
		if PermissionMatches(grant, permission) {
			return true
		}
	}
	return false
}

func PermissionMatches(grant string, permission string) bool {
	grant = strings.TrimSpace(grant)
	permission = strings.TrimSpace(permission)

	if grant == "" || permission == "" {
		return false
	}

	if grant == "*" || strings.EqualFold(grant, "ALL") {
		return true
	}

	if grant == permission {
		return true
	}

	if strings.HasSuffix(grant, "*") {
		prefix := strings.TrimSuffix(grant, "*")
		return strings.HasPrefix(permission, prefix)
	}

	return false
}

func CapabilityPolicies() []CapabilityPolicy {
	return []CapabilityPolicy{
		{
			Key:     "command_execution",
			Name:    "集群命令执行",
			Enabled: false,
			Reason:  "安全基线为只读平台，暂不开放在管理节点执行命令的能力。",
		},
		{
			Key:     "file_distribution",
			Name:    "文件分发",
			Enabled: false,
			Reason:  "涉及写入远端节点，待权限、审批和审计闭环后再评估。",
		},
		{
			Key:     "readonly_inventory",
			Name:    "只读资产与状态查询",
			Enabled: true,
			Reason:  "当前阶段优先建设低风险查询、审计和状态聚合能力。",
		},
	}
}
