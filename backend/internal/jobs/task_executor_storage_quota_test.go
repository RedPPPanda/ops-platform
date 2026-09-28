package jobs

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestStorageQuotaSampleForMetricAcceptsUserLabelFallback(t *testing.T) {
	row := storageQuotaSampleForMetric(map[string]*models.StorageQuotaSample{}, models.Cluster{ID: 7}, prometheusQueryResult{
		Metric: map[string]string{
			"filesystem":  "gpfsdev",
			"quota_scope": "fileset",
			"fileset":     "home",
			"object_type": "user",
			"user":        "alice",
			"uid":         "1001",
		},
	}, time.Unix(100, 0))
	if row.ObjectName != "alice" || row.ObjectID != "1001" {
		t.Fatalf("expected user/uid labels to form the quota identity, got %#v", row)
	}
}
