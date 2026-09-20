package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type HTTPDoer interface {
	Do(request *http.Request) (*http.Response, error)
}

type WebhookRequest struct {
	URL         string
	Method      string
	ContentType string
	Headers     map[string]string
	Payload     string
	Timeout     time.Duration
}

type WebhookResult struct {
	StatusCode int
	Body       string
}

// WebhookSender performs webhook transport only. Policy matching, payload
// rendering, recipient selection, and delivery persistence remain outside it.
type WebhookSender struct {
	Client       HTTPDoer
	MaxBodyBytes int64
}

func (sender WebhookSender) Send(ctx context.Context, input WebhookRequest) (WebhookResult, error) {
	if strings.TrimSpace(input.URL) == "" {
		return WebhookResult{}, fmt.Errorf("webhook url is required")
	}
	method := strings.ToUpper(strings.TrimSpace(input.Method))
	if method == "" {
		method = http.MethodPost
	}
	contentType := strings.TrimSpace(input.ContentType)
	if contentType == "" {
		contentType = "application/json"
	}
	timeout := input.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, input.URL, bytes.NewBufferString(input.Payload))
	if err != nil {
		return WebhookResult{}, err
	}
	req.Header.Set("Content-Type", contentType)
	for key, value := range input.Headers {
		req.Header.Set(key, value)
	}
	client := sender.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return WebhookResult{}, err
	}
	defer resp.Body.Close()
	limit := sender.MaxBodyBytes
	if limit <= 0 {
		limit = 4096
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
	result := WebhookResult{StatusCode: resp.StatusCode, Body: string(body)}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return result, fmt.Errorf("webhook returned status %d", resp.StatusCode)
	}
	if err := WebhookBusinessError(body); err != nil {
		return result, err
	}
	return result, nil
}

func WebhookBusinessError(body []byte) error {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	for _, key := range []string{"code", "errcode"} {
		if raw, ok := parsed[key]; ok && responseCode(raw) != 0 {
			message := firstNonEmpty(strings.TrimSpace(fmt.Sprint(parsed["msg"])), strings.TrimSpace(fmt.Sprint(parsed["errmsg"])))
			if message == "" || message == "<nil>" {
				message = "webhook business error"
			}
			return fmt.Errorf("%s=%v: %s", key, raw, message)
		}
	}
	return nil
}

func responseCode(raw any) int {
	switch typed := raw.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	case string:
		value, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return value
		}
	}
	return 0
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}
