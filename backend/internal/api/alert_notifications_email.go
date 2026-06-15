package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

func executeEmailAlertNotification(ctx context.Context, channel models.AlertNotificationChannel, payload string) (int, string, error) {
	config := ensureJSONB(channel.Config)
	host := configString(config, "smtp_host", "")
	if host == "" {
		return 0, "", fmt.Errorf("smtp_host is required")
	}
	port := configInt(config, "smtp_port", 25)
	from := configString(config, "from", "")
	if from == "" {
		return 0, "", fmt.Errorf("from is required")
	}
	to := configStringListValue(config["to"])
	if len(to) == 0 {
		return 0, "", fmt.Errorf("to is required")
	}
	cc := configStringListValue(config["cc"])
	subject := configString(config, "subject", "运维平台告警通知")
	body := emailNotificationBody(payload)
	contentType := defaultString(configString(config, "content_type", ""), "text/plain; charset=UTF-8")
	message := buildEmailMessage(from, to, cc, subject, contentType, body)

	timeout := time.Duration(configInt(config, "timeout_seconds", 10)) * time.Second
	sendCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		errCh <- sendSMTPMail(config, host, port, from, append(append([]string{}, to...), cc...), message)
	}()
	select {
	case <-sendCtx.Done():
		return 0, "", sendCtx.Err()
	case err := <-errCh:
		if err != nil {
			return 0, "", err
		}
		return 250, "email sent", nil
	}
}

func sendSMTPMail(config models.JSONB, host string, port int, from string, recipients []string, message []byte) error {
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	username := configString(config, "username", "")
	password := configString(config, "password", "")
	authHost := defaultString(configString(config, "auth_host", ""), host)
	mode := strings.ToLower(configString(config, "security", "starttls"))
	if mode == "ssl" || mode == "tls" {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: authHost})
		if err != nil {
			return err
		}
		defer conn.Close()
		client, err := smtp.NewClient(conn, authHost)
		if err != nil {
			return err
		}
		defer client.Close()
		return sendSMTPClientMail(client, username, password, authHost, from, recipients, message)
	}
	client, err := smtp.Dial(addr)
	if err != nil {
		return err
	}
	defer client.Close()
	if mode == "starttls" {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: authHost}); err != nil {
				return err
			}
		}
	}
	return sendSMTPClientMail(client, username, password, authHost, from, recipients, message)
}

func sendSMTPClientMail(client *smtp.Client, username string, password string, authHost string, from string, recipients []string, message []byte) error {
	if username != "" || password != "" {
		if err := client.Auth(smtp.PlainAuth("", username, password, authHost)); err != nil {
			return err
		}
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	for _, recipient := range recipients {
		if err := client.Rcpt(recipient); err != nil {
			return err
		}
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write(message); err != nil {
		_ = writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func buildEmailMessage(from string, to []string, cc []string, subject string, contentType string, body string) []byte {
	headers := []string{
		"From: " + from,
		"To: " + strings.Join(to, ", "),
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: " + contentType,
	}
	if len(cc) > 0 {
		headers = append(headers, "Cc: "+strings.Join(cc, ", "))
	}
	return []byte(strings.Join(headers, "\r\n") + "\r\n\r\n" + body)
}

func emailNotificationBody(payload string) string {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(payload), &parsed); err == nil {
		if text, ok := parsed["text"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return payload
}

func configStringListValue(raw any) []string {
	switch typed := raw.(type) {
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
				result = append(result, text)
			}
		}
		return result
	case []string:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := strings.TrimSpace(item); text != "" {
				result = append(result, text)
			}
		}
		return result
	case string:
		parts := strings.Split(typed, ",")
		result := make([]string, 0, len(parts))
		for _, part := range parts {
			if text := strings.TrimSpace(part); text != "" {
				result = append(result, text)
			}
		}
		return result
	default:
		return nil
	}
}
