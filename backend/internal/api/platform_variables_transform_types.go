package api

import (
	"time"

	"ops-platform/backend/internal/models"
)

type transformInputConfig struct {
	Key       string
	Alias     string
	Required  bool
	Aggregate string
}

type transformInputSample struct {
	Variable models.PlatformVariable
	Sample   models.PlatformVariableSample
}

type transformGroup struct {
	ClusterID   *uint
	NodeID      *uint
	SubjectType string
	SubjectKey  string
	Labels      models.JSONB
	ObservedAt  time.Time
	Inputs      map[string][]transformInputSample
}
