package extensions

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
)

type ProviderRegistry struct {
	mu        sync.RWMutex
	providers map[string]Provider
}

func NewProviderRegistry() *ProviderRegistry {
	return &ProviderRegistry{providers: map[string]Provider{}}
}

func (registry *ProviderRegistry) Register(provider Provider) error {
	if provider == nil {
		return fmt.Errorf("extension provider is nil")
	}
	manifest := provider.Manifest()
	if err := manifest.Validate(); err != nil {
		return err
	}
	key := strings.TrimSpace(manifest.Key)
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.providers[key]; exists {
		return fmt.Errorf("extension provider already registered: %s", key)
	}
	registry.providers[key] = provider
	return nil
}

func (registry *ProviderRegistry) Get(key string) (Provider, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	provider, ok := registry.providers[strings.TrimSpace(key)]
	return provider, ok
}

func (registry *ProviderRegistry) Manifests() []Manifest {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	items := make([]Manifest, 0, len(registry.providers))
	for _, provider := range registry.providers {
		items = append(items, provider.Manifest())
	}
	return sortedManifestKeys(items)
}

// Capabilities returns validated capability metadata from providers that have
// opted into the common observation/rule-editor contract. Providers without
// this optional interface remain usable through the legacy finding path while
// they are migrated.
func (registry *ProviderRegistry) Capabilities() ([]CapabilityCatalog, error) {
	registry.mu.RLock()
	providers := make([]Provider, 0, len(registry.providers))
	for _, provider := range registry.providers {
		providers = append(providers, provider)
	}
	registry.mu.RUnlock()

	items := make([]CapabilityCatalog, 0, len(providers))
	for _, provider := range providers {
		capabilityProvider, ok := provider.(CapabilityProvider)
		if !ok {
			continue
		}
		catalog := capabilityProvider.Capabilities()
		if err := catalog.Validate(); err != nil {
			return nil, fmt.Errorf("extension %s returned invalid capabilities: %w", provider.Manifest().Key, err)
		}
		if catalog.ProviderKey != provider.Manifest().Key {
			return nil, fmt.Errorf("extension %s capability provider_key %q does not match manifest", provider.Manifest().Key, catalog.ProviderKey)
		}
		items = append(items, catalog)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ProviderKey < items[j].ProviderKey })
	return items, nil
}

// Observe invokes the optional standard observation source and validates its
// output before it crosses the provider boundary.
func (registry *ProviderRegistry) Observe(ctx context.Context, request ObservationRequest) (ObservationResult, error) {
	if err := request.Validate(); err != nil {
		return ObservationResult{}, err
	}
	provider, ok := registry.Get(request.ExtensionKey)
	if !ok {
		return ObservationResult{}, fmt.Errorf("extension provider not found: %s", request.ExtensionKey)
	}
	source, ok := provider.(ObservationSource)
	if !ok {
		return ObservationResult{}, fmt.Errorf("extension provider does not expose observations: %s", request.ExtensionKey)
	}
	result, err := source.Observe(ctx, request)
	if err != nil {
		return ObservationResult{}, err
	}
	if err := result.Validate(); err != nil {
		return ObservationResult{}, fmt.Errorf("extension %s returned invalid observation result: %w", request.ExtensionKey, err)
	}
	return result, nil
}

type TaskRegistry struct {
	mu       sync.RWMutex
	handlers map[string]TaskHandler
}

func NewTaskRegistry() *TaskRegistry {
	return &TaskRegistry{handlers: map[string]TaskHandler{}}
}

func (registry *TaskRegistry) Register(handler TaskHandler) error {
	if handler == nil {
		return fmt.Errorf("extension task handler is nil")
	}
	taskType := strings.TrimSpace(handler.Type())
	if taskType == "" {
		return fmt.Errorf("extension task handler type is required")
	}
	manifest := handler.Manifest()
	if err := manifest.Validate(); err != nil {
		return err
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.handlers[taskType]; exists {
		return fmt.Errorf("extension task handler already registered: %s", taskType)
	}
	for existingType, existing := range registry.handlers {
		if existing.Manifest().Key == manifest.Key {
			return fmt.Errorf("extension manifest already registered by task %s: %s", existingType, manifest.Key)
		}
	}
	registry.handlers[taskType] = handler
	return nil
}

func (registry *TaskRegistry) Get(taskType string) (TaskHandler, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	handler, ok := registry.handlers[strings.TrimSpace(taskType)]
	return handler, ok
}

func (registry *TaskRegistry) List() []TaskHandler {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	items := make([]TaskHandler, 0, len(registry.handlers))
	for _, handler := range registry.handlers {
		items = append(items, handler)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Type() < items[j].Type() })
	return items
}

// Evaluate is a small guard used by callers that resolve providers from a
// registry. It validates the request identity before invoking provider code.
func (registry *ProviderRegistry) Evaluate(ctx context.Context, request EvaluationRequest) (EvaluationResult, error) {
	if err := request.Validate(); err != nil {
		return EvaluationResult{}, err
	}
	provider, ok := registry.Get(request.ExtensionKey)
	if !ok {
		return EvaluationResult{}, fmt.Errorf("extension provider not found: %s", request.ExtensionKey)
	}
	result, err := provider.Evaluate(ctx, request)
	if err != nil {
		return EvaluationResult{}, err
	}
	if err := result.ValidateFor(request.ExtensionKey); err != nil {
		return EvaluationResult{}, fmt.Errorf("extension %s returned invalid evaluation result: %w", request.ExtensionKey, err)
	}
	return result, nil
}
