package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestParseUserEmailSyncRecordsAcceptsSingleUserObject(t *testing.T) {
	config := models.UserEmailSyncConfig{ItemsPath: "data", EmailPath: "email"}
	records, err := parseUserEmailSyncRecords([]byte(`{"code":0,"data":{"email":"user@example.com"}}`), config, "test")
	if err != nil {
		t.Fatalf("parse single-user response: %v", err)
	}
	if len(records) != 1 || records[0].Username != "test" || records[0].Email != "user@example.com" {
		t.Fatalf("unexpected records: %#v", records)
	}
}

func TestParseUserEmailSyncRecordsKeepsArrayResponse(t *testing.T) {
	config := models.UserEmailSyncConfig{ItemsPath: "data", UsernamePath: "account", EmailPath: "email"}
	records, err := parseUserEmailSyncRecords([]byte(`{"data":[{"account":"alice","email":"alice@example.com"}]}`), config, "")
	if err != nil {
		t.Fatalf("parse array response: %v", err)
	}
	if len(records) != 1 || records[0].Username != "alice" {
		t.Fatalf("unexpected records: %#v", records)
	}
}
