package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net"
	"net/smtp"
	"net/textproto"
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
	if images := emailInlineImages(config["inline_images"]); len(images) > 0 {
		message = buildEmailMessageWithInlineImages(from, to, cc, subject, contentType, body, images)
	}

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

type emailInlineImage struct{ ContentID, Filename, MimeType, Data string }

func emailInlineImages(raw any) []emailInlineImage {
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var images []emailInlineImage
	_ = json.Unmarshal(encoded, &images)
	return images
}

func buildEmailMessageWithInlineImages(from string, to, cc []string, subject, contentType, body string, images []emailInlineImage) []byte {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	headers := []string{"From: " + from, "To: " + strings.Join(to, ", "), "Subject: " + subject, "MIME-Version: 1.0", "Content-Type: multipart/related; boundary=" + writer.Boundary()}
	if len(cc) > 0 {
		headers = append(headers, "Cc: "+strings.Join(cc, ", "))
	}
	buffer.WriteString(strings.Join(headers, "\r\n") + "\r\n\r\n")
	textHeader := textproto.MIMEHeader{}
	textHeader.Set("Content-Type", contentType)
	textHeader.Set("Content-Transfer-Encoding", "8bit")
	part, _ := writer.CreatePart(textHeader)
	_, _ = part.Write([]byte(body))
	for _, item := range images {
		data, err := base64.StdEncoding.DecodeString(item.Data)
		if err != nil {
			continue
		}
		header := textproto.MIMEHeader{}
		header.Set("Content-Type", defaultString(item.MimeType, "image/png"))
		header.Set("Content-Transfer-Encoding", "base64")
		header.Set("Content-ID", "<"+strings.Trim(item.ContentID, "<>")+">")
		header.Set("Content-Disposition", `inline; filename="`+defaultString(item.Filename, "resource.png")+`"`)
		part, _ = writer.CreatePart(header)
		encoded := base64.StdEncoding.EncodeToString(data)
		for len(encoded) > 76 {
			_, _ = part.Write([]byte(encoded[:76] + "\r\n"))
			encoded = encoded[76:]
		}
		_, _ = part.Write([]byte(encoded + "\r\n"))
	}
	_ = writer.Close()
	return buffer.Bytes()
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
