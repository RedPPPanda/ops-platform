package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestAlertNotificationChannelAvailabilitySkipsUnimplementedSMS(t *testing.T) {
	if alertNotificationChannelAvailable(models.AlertNotificationChannel{Type: "sms"}) {
		t.Fatal("SMS without a provider must not enter the background delivery path")
	}
	if alertNotificationChannelAvailable(models.AlertNotificationChannel{Type: "SMS"}) {
		t.Fatal("SMS channel type matching must be case-insensitive")
	}
	if !alertNotificationChannelAvailable(models.AlertNotificationChannel{Type: "webhook"}) {
		t.Fatal("implemented notification channels must remain available")
	}
}
