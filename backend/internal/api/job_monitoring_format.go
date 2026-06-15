package api

import (
	"fmt"
	"math"
	"time"
)

func formatBytesForDisplay(value float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	size := value
	unit := 0
	for size >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", size, units[unit])
}

func formatDurationForDisplay(value float64) string {
	if value < 0 || !isFiniteFloat(value) {
		return "-"
	}
	seconds := int64(value + 0.5)
	days := seconds / 86400
	seconds %= 86400
	hours := seconds / 3600
	seconds %= 3600
	minutes := seconds / 60
	seconds %= 60
	if days > 0 {
		return fmt.Sprintf("%dd %02d:%02d:%02d", days, hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
}

func formatJobTimeValue(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}

func unixSecondsTime(value float64) *time.Time {
	if value <= 0 || !isFiniteFloat(value) {
		return nil
	}
	seconds := int64(value)
	nanos := int64((value - float64(seconds)) * 1e9)
	t := time.Unix(seconds, nanos).UTC()
	return &t
}

func finitePointer(value float64) *float64 {
	if !isFiniteFloat(value) {
		return nil
	}
	return &value
}

func isFiniteFloat(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
