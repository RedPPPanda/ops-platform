package services

type RoleDefinition struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"display_name"`
	Description string   `json:"description"`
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
		Permissions: []string{
			"system:read",
			"user:read",
			"role:read",
			"audit:read",
			"asset:read",
			"job:read",
			"alert:read",
		},
	},
	"auditor": {
		Name:        "auditor",
		DisplayName: "审计员",
		Description: "可查看审计日志与只读平台状态。",
		Permissions: []string{
			"system:read",
			"audit:read",
		},
	},
	"operator": {
		Name:        "operator",
		DisplayName: "运维人员",
		Description: "可查看资产、作业和告警，不具备命令执行能力。",
		Permissions: []string{
			"system:read",
			"asset:read",
			"job:read",
			"alert:read",
		},
	},
	"readonly": {
		Name:        "readonly",
		DisplayName: "只读用户",
		Description: "仅可查看基础平台状态。",
		Permissions: []string{
			"system:read",
		},
	},
}

func RoleDefinitions() []RoleDefinition {
	roles := []RoleDefinition{
		roleDefinitions["admin"],
		roleDefinitions["auditor"],
		roleDefinitions["operator"],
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

func HasPermission(role string, permission string) bool {
	for _, item := range PermissionsForRole(role) {
		if item == permission {
			return true
		}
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
