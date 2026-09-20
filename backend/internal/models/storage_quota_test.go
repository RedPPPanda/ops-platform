package models

import "testing"

func TestValidateStorageQuotaScopeRequiresExplicitMatchingFileset(t *testing.T) {
	tests := []struct {
		name    string
		scope   string
		fileset string
		valid   bool
	}{
		{name: "filesystem scope has empty fileset", scope: StorageQuotaScopeFilesystem, fileset: "", valid: true},
		{name: "fileset scope has named fileset", scope: StorageQuotaScopeFileset, fileset: "home", valid: true},
		{name: "missing scope", scope: "", fileset: "", valid: false},
		{name: "unknown scope", scope: "root", fileset: "", valid: false},
		{name: "filesystem scope cannot carry fileset", scope: StorageQuotaScopeFilesystem, fileset: "home", valid: false},
		{name: "fileset scope cannot have empty fileset", scope: StorageQuotaScopeFileset, fileset: "", valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateStorageQuotaScope(tt.scope, tt.fileset)
			if (err == nil) != tt.valid {
				t.Fatalf("ValidateStorageQuotaScope(%q, %q) error=%v, valid=%t", tt.scope, tt.fileset, err, tt.valid)
			}
		})
	}
}

func TestNormalizeStorageQuotaScope(t *testing.T) {
	if normalized, ok := NormalizeStorageQuotaScope(" FILESYSTEM "); !ok || normalized != StorageQuotaScopeFilesystem {
		t.Fatalf("filesystem scope normalization = %q, %t", normalized, ok)
	}
	if normalized, ok := NormalizeStorageQuotaScope("unknown"); ok || normalized != "" {
		t.Fatalf("unknown scope normalization = %q, %t", normalized, ok)
	}
}
