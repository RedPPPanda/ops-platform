package jobs

import (
	"sort"

	"ops-platform/backend/internal/models"
)

func taskSection(config models.JSONB, key string) models.JSONB {
	section, ok := configMap(config, key)
	if !ok {
		return models.JSONB{}
	}
	return section
}

func taskSectionString(section models.JSONB, key string, fallback string) string {
	return configString(section, key, fallback)
}

func taskSectionInt(section models.JSONB, key string, fallback int) int {
	return configInt(section, key, fallback)
}

func taskSectionBool(section models.JSONB, key string, fallback bool) bool {
	return configBool(section, key, fallback)
}

func taskSectionUintSet(section models.JSONB, key string) map[uint]struct{} {
	return configUintSet(section, key)
}

func taskSectionStringSet(section models.JSONB, key string) map[string]struct{} {
	return configStringSet(section, key)
}

func taskSectionStringList(section models.JSONB, key string) []string {
	values := taskSectionStringSet(section, key)
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
