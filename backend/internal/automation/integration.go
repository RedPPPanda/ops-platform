package automation

import (
	"context"

	"ops-platform/backend/internal/models"
)

type NotificationRequest struct {
	ChannelKey            string
	Recipient             string
	RecipientOnly         bool
	Subject               string
	Content               string
	IdempotencyKey        string
	CooldownKey           string
	RepeatIntervalSeconds int
	ContentType           string
	InlineImages          []InlineImage
}

type InlineImage struct {
	ContentID string
	Filename  string
	MimeType  string
	Data      string
}

type HTTPRequest struct {
	ConnectorKey   string
	Operation      string
	Body           string
	TimeoutSeconds int
}

type Integration interface {
	SendNotification(ctx context.Context, request NotificationRequest) (models.JSONB, error)
	ResolveUserEmail(ctx context.Context, username, connectorKey string) (models.JSONB, bool, error)
	ExecuteHTTPRequest(ctx context.Context, request HTTPRequest) (models.JSONB, error)
}
