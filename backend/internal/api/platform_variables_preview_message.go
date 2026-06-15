package api

import "ops-platform/backend/internal/models"

func platformVariablePreviewMessage(variable models.PlatformVariable, samples []PlatformVariablePreviewSample) string {
	if len(samples) == 0 {
		return "预览成功，但当前条件没有返回样本。请检查集群、节点筛选、变量字段或底层查询是否有数据。"
	}
	schema := platformVariableSchemaFor(variable)
	switch schema.RuntimeType {
	case "job_monitoring":
		switch platformVariableParameterKind(variable.Config) {
		case "object_identity", "object_field":
			return "该参数从作业监控按配置聚合出的作业对象读取字段，不直接执行单独的 PromQL。"
		case "metric_query":
			return "该参数作为作业监控查询源参与作业聚合，具体合并方式由同 kind 的聚合规则参数声明。"
		case "aggregation_rule":
			return "该参数定义作业监控聚合动作，不直接查询 Prometheus；预览展示应用聚合后的作业样本。"
		case "top":
			return "该参数定义作业监控 Top 视图配置，不直接查询 Prometheus。"
		case "summary":
			return "该参数定义作业监控汇总视图配置，不直接查询 Prometheus。"
		}
		return "该参数由作业监控运行时按 schema 配置处理。"
	case "node_health":
		return "该变量从节点健康表格列读取，查询逻辑由节点健康模板列和平台变量共同决定。"
	case "promql":
		if _, ok := configMap(variable.Config, "extract_rule"); ok {
			return "该变量执行 config.query 中的 PromQL，并按 extract_rule 转换成平台变量样本。"
		}
		return "该变量直接执行 config.query 中的 PromQL；未配置 extract_rule 时会使用 subject_label 等旧字段生成样本。"
	case "transform":
		return "该变量读取 inputs 指定的平台变量样本，并按 transform_rule 生成新的平台变量样本。"
	case "datasource":
		return "该变量定义数据源发现或同步规则，不直接作为业务展示字段；预览展示规则配置和示例值。"
	case "scheduler":
		return "该变量定义调度器规则，不直接查询 Prometheus；预览展示规则配置和示例值。"
	}
	return ""
}
