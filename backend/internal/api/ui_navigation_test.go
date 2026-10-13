package api

import "testing"

func TestNormalizeLegacyBusinessRoutePreservesStaticAssetPaths(t *testing.T) {
	cases := map[string]string{
		"/assets":                 "/asset-management",
		"/assets/clusters/:id":    "/asset-management/clusters/:id",
		"/assets/nodes/:id":       "/asset-management/nodes/:id",
		"/assets/index.js":        "/assets/index.js",
		"/api/v1/assets/clusters": "/api/v1/assets/clusters",
		"/asset-management":       "/asset-management",
	}
	for input, want := range cases {
		if got := normalizeLegacyBusinessRoute(input); got != want {
			t.Errorf("normalizeLegacyBusinessRoute(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestNormalizeUINavigationItemsRepairsLegacyAssetPath(t *testing.T) {
	items := normalizeUINavigationItems([]UINavItem{{Key: "assets", Title: "Assets", Path: "/assets", Enabled: true}})
	if len(items) != 1 || items[0].Path != "/asset-management" {
		t.Fatalf("legacy asset navigation was not normalized: %#v", items)
	}
}

func TestNormalizeUINavigationFeaturesPreservesLegacyFeatureAndExplicitDisable(t *testing.T) {
	if !normalizeUINavigationFeatures(nil)["monitoring.login_node_governance"] {
		t.Fatal("existing navigation config should retain the historical governance tab by default")
	}
	if normalizeUINavigationFeatures(map[string]bool{"monitoring.login_node_governance": false})["monitoring.login_node_governance"] {
		t.Fatal("explicit feature disable must be preserved")
	}
}
