package api

import (
	"strconv"
	"time"
)

func prometheusRangeTimestamp(raw any) (time.Time, bool) {
	switch value := raw.(type) {
	case float64:
		seconds := int64(value)
		nanos := int64((value - float64(seconds)) * 1e9)
		return time.Unix(seconds, nanos), true
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return time.Time{}, false
		}
		seconds := int64(parsed)
		nanos := int64((parsed - float64(seconds)) * 1e9)
		return time.Unix(seconds, nanos), true
	default:
		return time.Time{}, false
	}
}

func prometheusRangeValue(raw any) (float64, bool) {
	switch value := raw.(type) {
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		return parsed, err == nil
	case float64:
		return value, true
	default:
		return 0, false
	}
}

type invalidQueryError string

func (err invalidQueryError) Error() string {
	return string(err)
}

func errInvalidQuery(message string) error {
	return invalidQueryError(message)
}
