package extensions

import (
	"fmt"
	"strings"
)

const (
	MetricValueNumber  = "number"
	MetricValueString  = "string"
	MetricValueBoolean = "boolean"
)

// CapabilityCatalog describes data that a provider can expose to the common
// rule editor. It is metadata, not a provider-specific form schema. In
// particular, v1 does not turn provider algorithm parameters into conditions
// or implement a general-purpose rule DSL.
type CapabilityCatalog struct {
	ContractVersion    string                        `json:"contract_version"`
	ProviderKey        string                        `json:"provider_key"`
	Version            string                        `json:"version"`
	Objects            []ObjectDescriptor            `json:"objects,omitempty"`
	Metrics            []MetricDescriptor            `json:"metrics,omitempty"`
	AdvancedParameters []AdvancedParameterDescriptor `json:"advanced_parameters,omitempty"`
}

type ObjectDescriptor struct {
	Key             string   `json:"key"`
	DisplayName     string   `json:"display_name"`
	IdentityFields  []string `json:"identity_fields"`
	DimensionFields []string `json:"dimension_fields,omitempty"`
	DisplayFields   []string `json:"display_fields,omitempty"`
}

type MetricDescriptor struct {
	Key          string   `json:"key"`
	DisplayName  string   `json:"display_name"`
	ObjectType   string   `json:"object_type"`
	ValueType    string   `json:"value_type"`
	Unit         string   `json:"unit,omitempty"`
	SemanticType string   `json:"semantic_type,omitempty"`
	Operators    []string `json:"operators"`
	Aggregations []string `json:"aggregations,omitempty"`
	Dimensions   []string `json:"dimensions,omitempty"`
	Filterable   bool     `json:"filterable"`
	Groupable    bool     `json:"groupable"`
}

// AdvancedParameterDescriptor is only a declaration point for provider
// internals that may later be exposed to an explicitly advanced editor. The
// v1 evaluator does not interpret these parameters.
type AdvancedParameterDescriptor struct {
	Key         string `json:"key"`
	DisplayName string `json:"display_name"`
	ValueType   string `json:"value_type"`
	Unit        string `json:"unit,omitempty"`
	Description string `json:"description,omitempty"`
}

func (catalog CapabilityCatalog) Validate() error {
	if strings.TrimSpace(catalog.ContractVersion) == "" {
		return fmt.Errorf("capability contract_version is required")
	}
	if strings.TrimSpace(catalog.ContractVersion) != ContractVersion {
		return fmt.Errorf("unsupported capability contract_version: %s", catalog.ContractVersion)
	}
	if strings.TrimSpace(catalog.ProviderKey) == "" {
		return fmt.Errorf("capability provider_key is required")
	}
	if strings.TrimSpace(catalog.Version) == "" {
		return fmt.Errorf("capability version is required")
	}

	objectKeys := map[string]struct{}{}
	for _, object := range catalog.Objects {
		if err := object.Validate(); err != nil {
			return err
		}
		if _, exists := objectKeys[object.Key]; exists {
			return fmt.Errorf("duplicate capability object: %s", object.Key)
		}
		objectKeys[object.Key] = struct{}{}
	}
	metricKeys := map[string]struct{}{}
	for _, metric := range catalog.Metrics {
		if err := metric.Validate(objectKeys); err != nil {
			return err
		}
		if _, exists := metricKeys[metric.Key]; exists {
			return fmt.Errorf("duplicate capability metric: %s", metric.Key)
		}
		metricKeys[metric.Key] = struct{}{}
	}
	parameterKeys := map[string]struct{}{}
	for _, parameter := range catalog.AdvancedParameters {
		if err := parameter.Validate(); err != nil {
			return err
		}
		if _, exists := parameterKeys[parameter.Key]; exists {
			return fmt.Errorf("duplicate capability advanced parameter: %s", parameter.Key)
		}
		parameterKeys[parameter.Key] = struct{}{}
	}
	return nil
}

func (object ObjectDescriptor) Validate() error {
	if strings.TrimSpace(object.Key) == "" || strings.TrimSpace(object.DisplayName) == "" {
		return fmt.Errorf("capability object key and display_name are required")
	}
	if len(object.IdentityFields) == 0 {
		return fmt.Errorf("capability object %s requires identity_fields", object.Key)
	}
	if err := validateDescriptorNames("identity field", object.IdentityFields); err != nil {
		return fmt.Errorf("capability object %s: %w", object.Key, err)
	}
	if err := validateDescriptorNames("dimension field", object.DimensionFields); err != nil {
		return fmt.Errorf("capability object %s: %w", object.Key, err)
	}
	if err := validateDescriptorNames("display field", object.DisplayFields); err != nil {
		return fmt.Errorf("capability object %s: %w", object.Key, err)
	}
	return nil
}

func (metric MetricDescriptor) Validate(objectKeys map[string]struct{}) error {
	if strings.TrimSpace(metric.Key) == "" || strings.TrimSpace(metric.DisplayName) == "" {
		return fmt.Errorf("capability metric key and display_name are required")
	}
	if _, exists := objectKeys[metric.ObjectType]; !exists {
		return fmt.Errorf("capability metric %s references unknown object_type %q", metric.Key, metric.ObjectType)
	}
	switch strings.TrimSpace(metric.ValueType) {
	case MetricValueNumber, MetricValueString, MetricValueBoolean:
	default:
		return fmt.Errorf("capability metric %s has unsupported value_type %q", metric.Key, metric.ValueType)
	}
	if len(metric.Operators) == 0 {
		return fmt.Errorf("capability metric %s requires operators", metric.Key)
	}
	if err := validateDescriptorNames("operator", metric.Operators); err != nil {
		return fmt.Errorf("capability metric %s: %w", metric.Key, err)
	}
	if err := validateDescriptorNames("aggregation", metric.Aggregations); err != nil {
		return fmt.Errorf("capability metric %s: %w", metric.Key, err)
	}
	if err := validateDescriptorNames("dimension", metric.Dimensions); err != nil {
		return fmt.Errorf("capability metric %s: %w", metric.Key, err)
	}
	return nil
}

func (parameter AdvancedParameterDescriptor) Validate() error {
	if strings.TrimSpace(parameter.Key) == "" || strings.TrimSpace(parameter.DisplayName) == "" {
		return fmt.Errorf("capability advanced parameter key and display_name are required")
	}
	switch strings.TrimSpace(parameter.ValueType) {
	case MetricValueNumber, MetricValueString, MetricValueBoolean:
	default:
		return fmt.Errorf("capability advanced parameter %s has unsupported value_type %q", parameter.Key, parameter.ValueType)
	}
	return nil
}

func validateDescriptorNames(kind string, values []string) error {
	seen := map[string]struct{}{}
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			return fmt.Errorf("%s cannot be empty", kind)
		}
		if _, exists := seen[value]; exists {
			return fmt.Errorf("duplicate %s: %s", kind, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

// CapabilityProvider is optional to keep existing providers source
// compatible while they are migrated. Providers that implement it become
// visible to the common capability API.
type CapabilityProvider interface {
	Capabilities() CapabilityCatalog
}
