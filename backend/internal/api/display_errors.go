package api

import "strings"

func safeMetricErrorMessage(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return ""
	}
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "connection refused"),
		strings.Contains(lower, "no such host"),
		strings.Contains(lower, "network is unreachable"),
		strings.Contains(lower, "connection reset"),
		strings.Contains(lower, "i/o timeout"):
		return "数据源连接失败"
	case strings.Contains(lower, "context deadline exceeded"),
		strings.Contains(lower, "client.timeout"),
		strings.Contains(lower, "timeout"):
		return "数据源查询超时"
	case strings.Contains(lower, "prometheus returned status"):
		return "数据源返回异常"
	case strings.Contains(lower, "parse error"),
		strings.Contains(lower, "bad_data"):
		return "指标查询配置错误"
	case strings.Contains(lower, "query"):
		return "指标查询失败"
	default:
		return "指标暂无数据"
	}
}
