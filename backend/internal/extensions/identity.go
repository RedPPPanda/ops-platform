package extensions

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"ops-platform/backend/internal/models"
)

// NewObjectIdentity builds a stable identity from the fields declared by an
// ObjectDescriptor. The key is derived from an ordered, typed field list; it
// does not depend on caller map iteration order or on an arbitrary delimiter
// concatenation. Fields not listed by the descriptor are retained for display
// and dimensions but cannot change object identity.
func NewObjectIdentity(descriptor ObjectDescriptor, fields models.JSONB) (ObjectIdentity, error) {
	if err := descriptor.Validate(); err != nil {
		return ObjectIdentity{}, err
	}
	type canonicalField struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	canonical := make([]canonicalField, 0, len(descriptor.IdentityFields)+1)
	canonical = append(canonical, canonicalField{Name: "object_type", Value: descriptor.Key})
	for _, fieldName := range descriptor.IdentityFields {
		raw, exists := fields[fieldName]
		if !exists || raw == nil {
			return ObjectIdentity{}, fmt.Errorf("object %s identity field %s is required", descriptor.Key, fieldName)
		}
		value, err := canonicalIdentityValue(raw)
		if err != nil {
			return ObjectIdentity{}, fmt.Errorf("object %s identity field %s: %w", descriptor.Key, fieldName, err)
		}
		canonical = append(canonical, canonicalField{Name: fieldName, Value: value})
	}
	encoded, err := json.Marshal(canonical)
	if err != nil {
		return ObjectIdentity{}, fmt.Errorf("marshal object %s identity: %w", descriptor.Key, err)
	}
	digest := sha256.Sum256(encoded)
	return ObjectIdentity{Key: hex.EncodeToString(digest[:]), Fields: fields}, nil
}

func canonicalIdentityValue(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return "string:" + strings.TrimSpace(typed), nil
	case bool:
		return "bool:" + strconv.FormatBool(typed), nil
	case int:
		return "number:" + strconv.FormatInt(int64(typed), 10), nil
	case int8:
		return "number:" + strconv.FormatInt(int64(typed), 10), nil
	case int16:
		return "number:" + strconv.FormatInt(int64(typed), 10), nil
	case int32:
		return "number:" + strconv.FormatInt(int64(typed), 10), nil
	case int64:
		return "number:" + strconv.FormatInt(typed, 10), nil
	case uint:
		return "number:" + strconv.FormatUint(uint64(typed), 10), nil
	case uint8:
		return "number:" + strconv.FormatUint(uint64(typed), 10), nil
	case uint16:
		return "number:" + strconv.FormatUint(uint64(typed), 10), nil
	case uint32:
		return "number:" + strconv.FormatUint(uint64(typed), 10), nil
	case uint64:
		return "number:" + strconv.FormatUint(typed, 10), nil
	case float32:
		return canonicalFloatIdentityValue(float64(typed))
	case float64:
		return canonicalFloatIdentityValue(typed)
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return "", fmt.Errorf("number is invalid")
		}
		return canonicalFloatIdentityValue(parsed)
	default:
		return "", fmt.Errorf("identity value must be scalar, got %T", value)
	}
}

func canonicalFloatIdentityValue(value float64) (string, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return "", fmt.Errorf("number must be finite")
	}
	return "number:" + strconv.FormatFloat(value, 'g', -1, 64), nil
}
