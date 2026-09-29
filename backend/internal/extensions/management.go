package extensions

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/models"
)

// ExecutionBindingKind identifies how an extension is invoked. A scheduled
// task is the first supported binding, but it is deliberately modeled as a
// binding rather than as the extension identity itself.
const ExecutionBindingScheduledTask = "scheduled_task"

// ConfigEditorMode controls how the platform renders an extension's
// configuration surface. Generic is the default and consumes ConfigSchema;
// custom is reserved for extensions that need a purpose-built editor.
const (
	ConfigEditorModeGeneric  = "generic"
	ConfigEditorModeCustom   = "custom"
	ConfigEditorModeReadOnly = "readonly"
	ConfigEditorModeDisabled = "disabled"
)

// ExtensionUICapabilities describes the management UI surface exposed by an
// extension. It is deliberately separate from Manifest.Capabilities, which
// describes runtime/provider capabilities rather than frontend sections.
type ExtensionUICapabilities struct {
	Configuration        string `json:"configuration"`
	Runtime              bool   `json:"runtime"`
	Shadow               bool   `json:"shadow"`
	Diagnostics          bool   `json:"diagnostics"`
	NotificationOutcomes bool   `json:"notification_outcomes"`
}

func (capabilities ExtensionUICapabilities) Validate() error {
	switch capabilities.Configuration {
	case ConfigEditorModeGeneric, ConfigEditorModeCustom, ConfigEditorModeReadOnly, ConfigEditorModeDisabled:
	default:
		return fmt.Errorf("unsupported UI configuration mode %q", capabilities.Configuration)
	}
	return nil
}

// ConfigFieldType is deliberately small. It describes presentation and
// validation for configuration that an extension already implements; it does
// not create new runtime capabilities.
type ConfigFieldType string

const (
	ConfigFieldTypeString     ConfigFieldType = "string"
	ConfigFieldTypeNumber     ConfigFieldType = "number"
	ConfigFieldTypeInteger    ConfigFieldType = "integer"
	ConfigFieldTypeBoolean    ConfigFieldType = "boolean"
	ConfigFieldTypePercentage ConfigFieldType = "percentage"
	ConfigFieldTypeDuration   ConfigFieldType = "duration"
	ConfigFieldTypeEnum       ConfigFieldType = "enum"
)

type ConfigOption struct {
	Value any    `json:"value"`
	Label string `json:"label"`
}

type ConfigVisibility struct {
	Key      string `json:"key"`
	Operator string `json:"operator"`
	Value    any    `json:"value,omitempty"`
}

// ConfigField is the stable runtime key plus UI metadata. Labels, help text,
// grouping and ordering can evolve independently of the key consumed by the
// management adapter and runtime.
type ConfigField struct {
	Key         string            `json:"key"`
	Label       string            `json:"label"`
	Type        ConfigFieldType   `json:"type"`
	Default     any               `json:"default"`
	Min         *float64          `json:"min,omitempty"`
	Max         *float64          `json:"max,omitempty"`
	Unit        string            `json:"unit,omitempty"`
	Description string            `json:"description,omitempty"`
	Placeholder string            `json:"placeholder,omitempty"`
	Order       int               `json:"order,omitempty"`
	Group       string            `json:"group,omitempty"`
	Required    bool              `json:"required,omitempty"`
	ReadOnly    bool              `json:"readonly,omitempty"`
	VisibleWhen *ConfigVisibility `json:"visible_when,omitempty"`
	Options     []ConfigOption    `json:"options,omitempty"`
}

// ConfigSchema is contributed by the extension management adapter. The first
// version intentionally supports only the fields needed by the current
// extensions; it is not a general-purpose rule DSL.
type ConfigSchema struct {
	Version     string        `json:"version"`
	Description string        `json:"description,omitempty"`
	Fields      []ConfigField `json:"fields"`
}

func (schema ConfigSchema) Validate() error {
	if strings.TrimSpace(schema.Version) == "" {
		return fmt.Errorf("config schema version is required")
	}
	seen := make(map[string]struct{}, len(schema.Fields))
	for _, field := range schema.Fields {
		key := strings.TrimSpace(field.Key)
		if key == "" {
			return fmt.Errorf("config schema field key is required")
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("config schema field %s is duplicated", key)
		}
		seen[key] = struct{}{}
		switch field.Type {
		case ConfigFieldTypeString, ConfigFieldTypeNumber, ConfigFieldTypeInteger,
			ConfigFieldTypeBoolean, ConfigFieldTypePercentage, ConfigFieldTypeDuration,
			ConfigFieldTypeEnum:
		default:
			return fmt.Errorf("config schema field %s has unsupported type %q", key, field.Type)
		}
		if field.Min != nil && field.Max != nil && *field.Min > *field.Max {
			return fmt.Errorf("config schema field %s has min greater than max", key)
		}
		if field.Type == ConfigFieldTypeEnum && len(field.Options) == 0 {
			return fmt.Errorf("config schema enum field %s must declare options", key)
		}
		if field.VisibleWhen != nil {
			if strings.TrimSpace(field.VisibleWhen.Key) == "" {
				return fmt.Errorf("config schema field %s visibility key is required", key)
			}
			switch field.VisibleWhen.Operator {
			case "==", "!=", "exists", "not_exists":
			default:
				return fmt.Errorf("config schema field %s has unsupported visibility operator %q", key, field.VisibleWhen.Operator)
			}
		}
	}
	return nil
}

// Defaults produces the transport-level default form from the same schema
// used by the editor. Adapters may still expose Defaults for compatibility,
// but built-in adapters derive that value from this method.
func (schema ConfigSchema) Defaults() models.JSONB {
	defaults := models.JSONB{}
	for _, field := range schema.Fields {
		defaults[field.Key] = field.Default
	}
	return defaults
}

// ValidateConfig provides platform-level structural validation. Extension
// adapters remain the final authority for business invariants and storage
// conversion.
func (schema ConfigSchema) ValidateConfig(config models.JSONB) error {
	if err := schema.Validate(); err != nil {
		return err
	}
	fields := make(map[string]ConfigField, len(schema.Fields))
	for _, field := range schema.Fields {
		fields[field.Key] = field
	}
	for key := range config {
		if _, ok := fields[key]; !ok {
			return fmt.Errorf("unknown configuration field %q", key)
		}
	}
	for _, field := range schema.Fields {
		value, present := config[field.Key]
		if !present {
			if field.Required && configFieldVisible(field, config) {
				return fmt.Errorf("configuration field %q is required", field.Key)
			}
			continue
		}
		if err := validateConfigValue(field, value); err != nil {
			return err
		}
		if field.Required && configFieldVisible(field, config) && configValueEmpty(value) {
			return fmt.Errorf("configuration field %q is required", field.Key)
		}
	}
	return nil
}

func configFieldVisible(field ConfigField, config models.JSONB) bool {
	condition := field.VisibleWhen
	if condition == nil {
		return true
	}
	value, present := config[condition.Key]
	switch condition.Operator {
	case "exists":
		return present && value != nil
	case "not_exists":
		return !present || value == nil
	case "==":
		return present && configValuesEqual(value, condition.Value)
	case "!=":
		return !present || !configValuesEqual(value, condition.Value)
	default:
		return false
	}
}

func configValuesEqual(left, right any) bool {
	if leftNumber, ok := configNumber(left); ok {
		if rightNumber, rightOK := configNumber(right); rightOK {
			return leftNumber == rightNumber
		}
	}
	return fmt.Sprint(left) == fmt.Sprint(right)
}

func configValueEmpty(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(typed) == ""
	default:
		return false
	}
}

func validateConfigValue(field ConfigField, value any) error {
	if value == nil {
		if field.Required {
			return fmt.Errorf("configuration field %q is required", field.Key)
		}
		return nil
	}
	switch field.Type {
	case ConfigFieldTypeString:
		if _, ok := value.(string); !ok {
			return fmt.Errorf("configuration field %q must be a string", field.Key)
		}
	case ConfigFieldTypeBoolean:
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("configuration field %q must be boolean", field.Key)
		}
	case ConfigFieldTypeNumber, ConfigFieldTypeInteger, ConfigFieldTypePercentage, ConfigFieldTypeDuration:
		number, ok := configNumber(value)
		if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
			return fmt.Errorf("configuration field %q must be numeric", field.Key)
		}
		if (field.Type == ConfigFieldTypeInteger || field.Type == ConfigFieldTypeDuration) && math.Trunc(number) != number {
			return fmt.Errorf("configuration field %q must be an integer", field.Key)
		}
		if field.Min != nil && number < *field.Min {
			return fmt.Errorf("configuration field %q must be at least %v", field.Key, *field.Min)
		}
		if field.Max != nil && number > *field.Max {
			return fmt.Errorf("configuration field %q must be at most %v", field.Key, *field.Max)
		}
	case ConfigFieldTypeEnum:
		matched := false
		for _, option := range field.Options {
			if configValuesEqual(value, option.Value) {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("configuration field %q has an unsupported value", field.Key)
		}
	}
	return nil
}

func configNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int8:
		return float64(typed), true
	case int16:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint8:
		return float64(typed), true
	case uint16:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	default:
		return 0, false
	}
}

// ExecutionBinding connects an extension instance to one runtime trigger.
// More trigger kinds can be added without changing the extension identity.
type ExecutionBinding struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
}

// ManagementRuntimeRequest contains the platform-owned state needed by an
// extension's management adapter to expose extension-specific runtime fields.
// It is intentionally separate from Provider evaluation so the management
// API does not need to know the provider's business fields.
type ManagementRuntimeRequest struct {
	Config      models.JSONB
	Now         time.Time
	LastDetails models.JSONB
}

// ManagementAdapter owns the extension-specific management surface. The
// evaluation, state, notification, and shadow engines remain platform-owned.
type ManagementAdapter interface {
	ConfigSchema() ConfigSchema
	Defaults() models.JSONB
	ConfigFromTask(taskConfig models.JSONB, taskEnabled bool, intervalSeconds int) (models.JSONB, error)
	ApplyConfig(existing models.JSONB, existingEnabled bool, existingIntervalSeconds int, form models.JSONB) (models.JSONB, bool, int, error)
	RuntimeStatus(context.Context, ManagementRuntimeRequest) (models.JSONB, error)
}

// ExtensionRegistration is the management metadata contributed by one
// extension. A registration may omit Binding when it is not currently
// scheduled, while still being discoverable by the platform.
type ExtensionRegistration struct {
	Manifest       Manifest
	Binding        *ExecutionBinding
	EditorMode     string
	ConfigEditor   string
	UICapabilities ExtensionUICapabilities
	Management     ManagementAdapter
}

func (registration ExtensionRegistration) Validate() error {
	if err := registration.Manifest.Validate(); err != nil {
		return err
	}
	if registration.Binding != nil {
		if strings.TrimSpace(registration.Binding.Kind) == "" {
			return fmt.Errorf("extension %s execution binding kind is required", registration.Manifest.Key)
		}
		if strings.TrimSpace(registration.Binding.Key) == "" {
			return fmt.Errorf("extension %s execution binding key is required", registration.Manifest.Key)
		}
	}
	if registration.Management == nil {
		return fmt.Errorf("extension %s management adapter is required", registration.Manifest.Key)
	}
	if registration.UICapabilities.Configuration != "" {
		if err := registration.UICapabilities.Validate(); err != nil {
			return fmt.Errorf("extension %s: %w", registration.Manifest.Key, err)
		}
	}
	if err := registration.Management.ConfigSchema().Validate(); err != nil {
		return fmt.Errorf("extension %s config schema is invalid: %w", registration.Manifest.Key, err)
	}
	switch registration.EditorMode {
	case "", ConfigEditorModeGeneric:
	case ConfigEditorModeCustom:
		if strings.TrimSpace(registration.ConfigEditor) == "" {
			return fmt.Errorf("extension %s custom config editor is required", registration.Manifest.Key)
		}
	default:
		return fmt.Errorf("extension %s has unsupported config editor mode %q", registration.Manifest.Key, registration.EditorMode)
	}
	return nil
}

// ManagementRegistry is the discoverable registry used by the extension
// management API. It is separate from the ProviderRegistry so a provider can
// exist without exposing a writable UI, while both registries use the same
// stable Manifest identity.
type ManagementRegistry struct {
	mu            sync.RWMutex
	registrations map[string]ExtensionRegistration
}

func NewManagementRegistry() *ManagementRegistry {
	return &ManagementRegistry{registrations: map[string]ExtensionRegistration{}}
}

func (registry *ManagementRegistry) Register(registration ExtensionRegistration) error {
	if registry == nil {
		return fmt.Errorf("extension management registry is nil")
	}
	if err := registration.Validate(); err != nil {
		return err
	}
	key := strings.TrimSpace(registration.Manifest.Key)
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.registrations[key]; exists {
		return fmt.Errorf("extension management registration already exists: %s", key)
	}
	registry.registrations[key] = registration
	return nil
}

func (registry *ManagementRegistry) Get(key string) (ExtensionRegistration, bool) {
	if registry == nil {
		return ExtensionRegistration{}, false
	}
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	registration, ok := registry.registrations[strings.TrimSpace(key)]
	return registration, ok
}

func (registry *ManagementRegistry) List() []ExtensionRegistration {
	if registry == nil {
		return nil
	}
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	items := make([]ExtensionRegistration, 0, len(registry.registrations))
	for _, registration := range registry.registrations {
		items = append(items, registration)
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Manifest.Key < items[j].Manifest.Key
	})
	return items
}
