package api

import (
	"fmt"
	"net/url"
	"strings"

	"ops-platform/backend/internal/models"
)

func dataSourceFromRequest(req DataSourceRequest, existing *models.DataSource) (models.DataSource, error) {
	dataSourceType := strings.ToLower(defaultString(req.Type, "prometheus"))
	if dataSourceType != "prometheus" {
		return models.DataSource{}, fmt.Errorf("unsupported data source type")
	}

	dataSourceURL := strings.TrimSpace(req.URL)
	if err := validateHTTPURL(dataSourceURL); err != nil {
		return models.DataSource{}, err
	}

	authType := strings.ToLower(defaultString(req.AuthType, "none"))
	if authType != "none" && authType != "basic" && authType != "bearer" {
		return models.DataSource{}, fmt.Errorf("unsupported auth type")
	}

	timeoutSeconds := req.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 5
	}
	if timeoutSeconds > 60 {
		timeoutSeconds = 60
	}

	password := strings.TrimSpace(req.Password)
	token := strings.TrimSpace(req.Token)
	if existing != nil {
		if password == "" {
			password = existing.Password
		}
		if token == "" {
			token = existing.Token
		}
	}

	return models.DataSource{
		Name:           strings.TrimSpace(req.Name),
		Type:           dataSourceType,
		URL:            strings.TrimRight(dataSourceURL, "/"),
		AuthType:       authType,
		Username:       strings.TrimSpace(req.Username),
		Password:       password,
		Token:          token,
		TimeoutSeconds: timeoutSeconds,
		Status:         defaultString(req.Status, "unknown"),
		Description:    strings.TrimSpace(req.Description),
		Config:         ensureJSONB(req.Config),
	}, nil
}

func validateHTTPURL(value string) error {
	parsed, err := url.ParseRequestURI(value)
	if err != nil {
		return fmt.Errorf("invalid url")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("url must use http or https")
	}
	if parsed.Host == "" {
		return fmt.Errorf("url host required")
	}
	return nil
}
