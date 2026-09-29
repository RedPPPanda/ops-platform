package notification

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWebhookSenderPreservesRequestConfiguration(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %s", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/custom+json" || r.Header.Get("X-Token") != "secret" {
			t.Errorf("headers = %#v", r.Header)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"code":0,"msg":"ok"}`))
	}))
	defer server.Close()

	result, err := (WebhookSender{}).Send(context.Background(), WebhookRequest{
		URL:         server.URL,
		Method:      "put",
		ContentType: "application/custom+json",
		Headers:     map[string]string{"X-Token": "secret"},
		Payload:     `{"hello":"world"}`,
		Timeout:     time.Second,
	})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if result.StatusCode != http.StatusAccepted || !strings.Contains(result.Body, `"code":0`) {
		t.Fatalf("result = %#v", result)
	}
}

func TestWebhookSenderReturnsHTTPAndBusinessErrors(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		want       string
	}{
		{name: "http status", statusCode: http.StatusBadGateway, body: "upstream failed", want: "status 502"},
		{name: "business code", statusCode: http.StatusOK, body: `{"code":19001,"msg":"invalid token"}`, want: "code=19001"},
		{name: "errcode string", statusCode: http.StatusOK, body: `{"errcode":"2","errmsg":"denied"}`, want: "errcode=2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.statusCode)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			result, err := (WebhookSender{}).Send(context.Background(), WebhookRequest{URL: server.URL})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want containing %q", err, tt.want)
			}
			if result.StatusCode != tt.statusCode || result.Body != tt.body {
				t.Fatalf("result = %#v", result)
			}
		})
	}
}

func TestWebhookSenderHonorsContextTimeout(t *testing.T) {
	sender := WebhookSender{Client: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		<-request.Context().Done()
		return nil, request.Context().Err()
	})}
	_, err := sender.Send(context.Background(), WebhookRequest{URL: "http://example.invalid", Timeout: time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want deadline exceeded", err)
	}
}

func TestWebhookSenderLimitsRecordedResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("123456789"))
	}))
	defer server.Close()

	result, err := (WebhookSender{MaxBodyBytes: 4}).Send(context.Background(), WebhookRequest{URL: server.URL})
	if err != nil {
		t.Fatalf("Send() error = %v", err)
	}
	if result.Body != "1234" {
		t.Fatalf("body = %q", result.Body)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) Do(request *http.Request) (*http.Response, error) {
	return fn(request)
}
