package automation

import (
	"context"

	"ops-platform/backend/internal/models"
)

type NotificationRequest struct {
	ChannelKey     string
	Recipient      string
	Subject        string
	Content        string
	IdempotencyKey string
}

type Integration interface {
	SendNotification(ctx context.Context, request NotificationRequest) (models.JSONB, error)
	ResolveUserEmail(ctx context.Context, username, connectorKey string) (models.JSONB, bool, error)
}
