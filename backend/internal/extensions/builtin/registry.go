package builtin

import (
	"ops-platform/backend/internal/extensions"
)

// NewProviderRegistry is the built-in provider assembly point. External
// providers can later be loaded through the same registry without exposing the
// database or notification implementation to provider code.
func NewProviderRegistry() *extensions.ProviderRegistry {
	registry := extensions.NewProviderRegistry()
	if err := registry.Register(NewJobHealthProvider()); err != nil {
		panic(err)
	}
	if err := registry.Register(NewStorageQuotaProvider()); err != nil {
		panic(err)
	}
	if err := registry.Register(NewSlurmOOMRiskProvider()); err != nil {
		panic(err)
	}
	return registry
}
