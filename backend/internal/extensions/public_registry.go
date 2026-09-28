package extensions

import "sync"

var (
	publicRegistryOnce       sync.Once
	publicManagementRegistry *ManagementRegistry
	publicProviderRegistry   *ProviderRegistry
)

// PublicManagementRegistry and PublicProviderRegistry are the public
// extension-platform registration points. The public build starts with no
// provider-specific instances; public extensions can register here without
// changing the management or runtime contracts.
func PublicManagementRegistry() *ManagementRegistry {
	publicRegistryOnce.Do(func() {
		publicManagementRegistry = NewManagementRegistry()
		publicProviderRegistry = NewProviderRegistry()
	})
	return publicManagementRegistry
}

func PublicProviderRegistry() *ProviderRegistry {
	PublicManagementRegistry()
	return publicProviderRegistry
}
