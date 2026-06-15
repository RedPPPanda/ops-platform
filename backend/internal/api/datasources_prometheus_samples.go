package api

import (
	"net/url"
	"strconv"
	"strings"
	"time"
)

func prometheusSampleValue(item PrometheusQueryResult) float64 {
	if len(item.Value) < 2 {
		return 0
	}

	switch value := item.Value[1].(type) {
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return 0
		}
		return parsed
	case float64:
		return value
	default:
		return 0
	}
}

func prometheusSampleTimestamp(item PrometheusQueryResult) *time.Time {
	if len(item.Value) < 1 {
		return nil
	}

	var seconds float64
	switch value := item.Value[0].(type) {
	case float64:
		seconds = value
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return nil
		}
		seconds = parsed
	default:
		return nil
	}
	if seconds <= 0 {
		return nil
	}

	sec := int64(seconds)
	nsec := int64((seconds - float64(sec)) * 1e9)
	observedAt := time.Unix(sec, nsec).UTC()
	return &observedAt
}

func hostnameFromInstance(instance string) string {
	instance = strings.TrimSpace(instance)
	if instance == "" {
		return ""
	}

	host := instance
	if strings.Contains(host, "://") {
		parsed, err := url.Parse(host)
		if err == nil {
			host = parsed.Host
		}
	}
	if strings.Contains(host, ":") {
		host = strings.Split(host, ":")[0]
	}
	return strings.TrimSpace(host)
}
