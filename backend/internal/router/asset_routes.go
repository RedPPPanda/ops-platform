package router

import (
	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerAssetRoutes(apiV1 *gin.RouterGroup) {
	assetRoutes := apiV1.Group("/assets")
	assetRoutes.Use(middleware.AuthRequired())
	{
		assetRoutes.GET(
			"/clusters",
			middleware.RequirePermission("asset_read_cluster"),
			middleware.Audit("asset.cluster.read", "cluster"),
			api.ListClusters,
		)
		assetRoutes.GET(
			"/clusters/:id",
			middleware.RequirePermission("asset_read_cluster"),
			middleware.Audit("asset.cluster.detail", "cluster"),
			api.GetCluster,
		)
		assetRoutes.GET(
			"/clusters/:id/status",
			middleware.RequirePermission("asset_read_cluster"),
			middleware.Audit("asset.cluster.status", "cluster"),
			api.GetClusterStatusSummary,
		)
		assetRoutes.GET(
			"/clusters/:id/metrics",
			middleware.RequirePermission("asset_read_cluster"),
			middleware.Audit("asset.cluster.metrics", "cluster"),
			api.GetClusterMetrics,
		)
		assetRoutes.GET(
			"/clusters/:id/monitoring",
			middleware.RequirePermission("asset_read_cluster"),
			middleware.Audit("asset.cluster.monitoring", "cluster"),
			api.GetClusterMonitoring,
		)
		assetRoutes.GET(
			"/clusters/:id/node-table-metrics",
			middleware.RequirePermission("asset_read_node"),
			middleware.Audit("asset.cluster.node_table_metrics", "node"),
			api.GetClusterNodeTableMetrics,
		)
		assetRoutes.GET(
			"/clusters/:id/nodes",
			middleware.RequirePermission("asset_read_node"),
			middleware.Audit("asset.cluster.nodes", "node"),
			api.ListClusterNodes,
		)
		assetRoutes.POST(
			"/clusters",
			middleware.RequirePermission("asset_write_cluster"),
			middleware.Audit("asset.cluster.create", "cluster"),
			api.CreateCluster,
		)
		assetRoutes.PUT(
			"/clusters/:id",
			middleware.RequirePermission("asset_write_cluster"),
			middleware.Audit("asset.cluster.update", "cluster"),
			api.UpdateCluster,
		)
		assetRoutes.DELETE(
			"/clusters/:id",
			middleware.RequirePermission("asset_write_cluster"),
			middleware.Audit("asset.cluster.delete", "cluster"),
			api.DeleteCluster,
		)
		assetRoutes.GET(
			"/nodes",
			middleware.RequirePermission("asset_read_node"),
			middleware.Audit("asset.node.read", "node"),
			api.ListNodes,
		)
		assetRoutes.GET(
			"/nodes/export",
			middleware.RequirePermission("asset_read_node"),
			middleware.Audit("asset.node.export", "node"),
			api.ExportNodes,
		)
		assetRoutes.POST(
			"/nodes/import",
			middleware.RequirePermission("asset_write_node"),
			middleware.Audit("asset.node.import", "node"),
			api.ImportNodes,
		)
		assetRoutes.GET(
			"/nodes/:id",
			middleware.RequirePermission("asset_read_node"),
			middleware.Audit("asset.node.detail", "node"),
			api.GetNode,
		)
		assetRoutes.GET(
			"/nodes/:id/status",
			middleware.RequirePermission("asset_read_node"),
			middleware.Audit("asset.node.status", "node"),
			api.GetNodeStatus,
		)
		assetRoutes.GET(
			"/nodes/:id/metrics",
			middleware.RequirePermission("asset_read_node"),
			middleware.Audit("asset.node.metrics", "node"),
			api.GetNodeMetrics,
		)
		assetRoutes.GET(
			"/nodes/:id/smart",
			middleware.RequirePermission("asset_read_node"),
			middleware.Audit("asset.node.smart", "node"),
			api.GetNodeSmart,
		)
		assetRoutes.POST(
			"/nodes",
			middleware.RequirePermission("asset_write_node"),
			middleware.Audit("asset.node.create", "node"),
			api.CreateNode,
		)
		assetRoutes.PUT(
			"/nodes/:id",
			middleware.RequirePermission("asset_write_node"),
			middleware.Audit("asset.node.update", "node"),
			api.UpdateNode,
		)
		assetRoutes.DELETE(
			"/nodes/:id",
			middleware.RequirePermission("asset_write_node"),
			middleware.Audit("asset.node.delete", "node"),
			api.DeleteNode,
		)
	}
}
