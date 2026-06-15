package api

import "strings"

func validateConfigModuleDependencies(builder *configDiagnosticsBuilder) {
	for _, key := range configProjectionVisibleOrder {
		projector, ok := configProjectionRegistry[key]
		if !ok || len(projector.Dependencies) == 0 {
			continue
		}
		for _, dependencyKey := range projector.Dependencies {
			validateConfigModuleDependency(builder, projector, dependencyKey)
		}
	}
}

func validateConfigModuleDependency(builder *configDiagnosticsBuilder, projector configProjectionProjector, dependencyKey string) {
	dependencyKey = strings.TrimSpace(dependencyKey)
	if dependencyKey == "" {
		return
	}
	dependency, ok := configProjectionRegistry[dependencyKey]
	if !ok {
		builder.addError("projection", projector.Key, "config module dependency is unknown", map[string]any{
			"module":         projector.DiagnosticKey,
			"category":       "config_dependency",
			"code":           "config_dependency.unknown",
			"path":           "dependencies[]",
			"suggestion":     "修正配置模块 registry 中的依赖 key，确保依赖模块已注册。",
			"dependency_key": dependencyKey,
		})
		return
	}
	status := configProjectionStatusForKey(dependencyKey)
	detail := map[string]any{
		"module":            projector.DiagnosticKey,
		"category":          "config_dependency",
		"path":              "dependencies[]",
		"dependency_key":    dependencyKey,
		"dependency_title":  firstNonEmpty(dependency.Title, dependencyKey),
		"dependency_status": status.Status,
	}
	if strings.TrimSpace(status.LastError) != "" {
		detail["dependency_error"] = status.LastError
	}
	switch status.Status {
	case "error":
		detail["code"] = "config_dependency.unhealthy"
		detail["suggestion"] = "先修复依赖模块的配置投影错误，再同步或使用当前模块。"
		builder.addError("projection", projector.Key, "config module dependency is unhealthy", detail)
	case "", "never_synced":
		detail["code"] = "config_dependency.never_synced"
		detail["suggestion"] = "先同步依赖模块，确认依赖配置已经投影到运行态。"
		builder.addWarning("projection", projector.Key, "config module dependency has never been synced", detail)
	}
}
