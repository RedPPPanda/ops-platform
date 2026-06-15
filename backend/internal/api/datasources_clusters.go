package api

import (
	"fmt"

	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

func replaceDataSourceClusters(tx *gorm.DB, dataSourceID uint, clusterIDs []uint) error {
	if err := tx.Where("data_source_id = ?", dataSourceID).Delete(&models.DataSourceCluster{}).Error; err != nil {
		return err
	}

	for _, clusterID := range uniqueUint(clusterIDs) {
		if !clusterExists(clusterID) {
			return fmt.Errorf("cluster not found")
		}
		binding := models.DataSourceCluster{DataSourceID: dataSourceID, ClusterID: clusterID}
		if err := tx.Create(&binding).Error; err != nil {
			return err
		}
	}

	return nil
}

func dataSourceClusterIDsFromCodes(codes []string) ([]uint, error) {
	ids := []uint{}
	seen := map[uint]struct{}{}
	for _, code := range codes {
		id, err := clusterIDByCode(code)
		if err != nil {
			return nil, err
		}
		if id == nil {
			continue
		}
		if _, ok := seen[*id]; ok {
			continue
		}
		ids = append(ids, *id)
		seen[*id] = struct{}{}
	}
	return ids, nil
}

func uniqueUint(values []uint) []uint {
	seen := make(map[uint]struct{}, len(values))
	result := make([]uint, 0, len(values))
	for _, value := range values {
		if value == 0 {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
