package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

type AlertNotificationChannelRequest struct {
	Key         string       `json:"key"`
	Name        string       `json:"name"`
	Type        string       `json:"type"`
	Enabled     *bool        `json:"enabled"`
	Config      models.JSONB `json:"config"`
	Description string       `json:"description"`
}

type AlertNotificationPolicyRequest struct {
	Key                   string       `json:"key"`
	Name                  string       `json:"name"`
	Enabled               *bool        `json:"enabled"`
	Match                 models.JSONB `json:"match"`
	Routes                models.JSONB `json:"routes"`
	Priority              int          `json:"priority"`
	RepeatIntervalSeconds int          `json:"repeat_interval_seconds"`
	Description           string       `json:"description"`
}

func alertNotificationChannelFromRequest(req AlertNotificationChannelRequest) (models.AlertNotificationChannel, error) {
	name := strings.TrimSpace(req.Name)
	key := strings.TrimSpace(req.Key)
	if name == "" {
		return models.AlertNotificationChannel{}, fmt.Errorf("name is required")
	}
	if key == "" {
		return models.AlertNotificationChannel{}, fmt.Errorf("key is required")
	}
	channelType := defaultString(strings.TrimSpace(req.Type), "webhook")
	if channelType != "webhook" && channelType != "email" && channelType != "platform" && channelType != "user_email" && channelType != "sms" {
		return models.AlertNotificationChannel{}, fmt.Errorf("unsupported channel type")
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	return models.AlertNotificationChannel{
		Key:         key,
		Name:        name,
		Type:        channelType,
		Enabled:     enabled,
		Config:      ensureJSONB(req.Config),
		Description: strings.TrimSpace(req.Description),
	}, nil
}

func alertNotificationPolicyFromRequest(req AlertNotificationPolicyRequest) (models.AlertNotificationPolicy, error) {
	name := strings.TrimSpace(req.Name)
	key := strings.TrimSpace(req.Key)
	if name == "" {
		return models.AlertNotificationPolicy{}, fmt.Errorf("name is required")
	}
	if key == "" {
		return models.AlertNotificationPolicy{}, fmt.Errorf("key is required")
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	priority := req.Priority
	if priority <= 0 {
		priority = 100
	}
	repeat := req.RepeatIntervalSeconds
	if repeat <= 0 {
		repeat = 1800
	}
	routes := ensureJSONB(req.Routes)
	if _, ok := routes["items"]; !ok {
		return models.AlertNotificationPolicy{}, fmt.Errorf("routes.items is required")
	}
	return models.AlertNotificationPolicy{
		Key:                   key,
		Name:                  name,
		Enabled:               enabled,
		Match:                 ensureJSONB(req.Match),
		Routes:                routes,
		Priority:              priority,
		RepeatIntervalSeconds: repeat,
		Description:           strings.TrimSpace(req.Description),
	}, nil
}
