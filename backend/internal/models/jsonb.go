package models

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

type JSONB map[string]any

// StringList stores a JSON string array while preserving a simple []string API.
type StringList []string

// MonitorFieldCondition is one predicate in a field mapping's ignore_when
// rule. Conditions in the same rule are evaluated with AND semantics.
type MonitorFieldCondition struct {
	FieldKey string `json:"field_key"`
	Operator string `json:"operator"`
	Value    string `json:"value,omitempty"`
}

type MonitorFieldConditions []MonitorFieldCondition

func (s StringList) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	bytes, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return string(bytes), nil
}

func (s *StringList) Scan(value any) error {
	if value == nil {
		*s = StringList{}
		return nil
	}
	var bytes []byte
	switch typed := value.(type) {
	case []byte:
		bytes = typed
	case string:
		bytes = []byte(typed)
	default:
		return fmt.Errorf("unsupported string list value type %T", value)
	}
	if len(bytes) == 0 {
		*s = StringList{}
		return nil
	}
	return json.Unmarshal(bytes, s)
}

func (conditions MonitorFieldConditions) Value() (driver.Value, error) {
	if conditions == nil {
		return "[]", nil
	}
	bytes, err := json.Marshal(conditions)
	if err != nil {
		return nil, err
	}
	return string(bytes), nil
}

func (conditions *MonitorFieldConditions) Scan(value any) error {
	if value == nil {
		*conditions = MonitorFieldConditions{}
		return nil
	}
	var bytes []byte
	switch typed := value.(type) {
	case []byte:
		bytes = typed
	case string:
		bytes = []byte(typed)
	default:
		return fmt.Errorf("unsupported monitor field conditions value type %T", value)
	}
	if len(bytes) == 0 {
		*conditions = MonitorFieldConditions{}
		return nil
	}
	return json.Unmarshal(bytes, conditions)
}

func (j JSONB) Value() (driver.Value, error) {
	if j == nil {
		return "{}", nil
	}

	bytes, err := json.Marshal(j)
	if err != nil {
		return nil, err
	}

	return string(bytes), nil
}

func (j *JSONB) Scan(value any) error {
	if value == nil {
		*j = JSONB{}
		return nil
	}

	var bytes []byte
	switch typed := value.(type) {
	case []byte:
		bytes = typed
	case string:
		bytes = []byte(typed)
	default:
		return fmt.Errorf("unsupported JSONB value type %T", value)
	}

	if len(bytes) == 0 {
		*j = JSONB{}
		return nil
	}

	var decoded map[string]any
	if err := json.Unmarshal(bytes, &decoded); err != nil {
		return err
	}

	*j = JSONB(decoded)
	return nil
}
