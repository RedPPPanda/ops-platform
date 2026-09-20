package api

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestBuildEmailMessageWithInlineImages(t *testing.T) {
	message := string(buildEmailMessageWithInlineImages(
		"sender@example.com",
		[]string{"user@example.com"},
		nil,
		"资源提醒",
		"text/html; charset=UTF-8",
		`<img src="cid:job-resource-chart">`,
		[]emailInlineImage{{
			ContentID: "job-resource-chart",
			Filename:  "resource.png",
			MimeType:  "image/png",
			Data:      base64.StdEncoding.EncodeToString([]byte("png-data")),
		}},
	))

	for _, expected := range []string{
		"Content-Type: multipart/related;",
		"Content-Type: text/html; charset=UTF-8",
		"Content-Id: <job-resource-chart>",
		`Content-Disposition: inline; filename="resource.png"`,
	} {
		if !strings.Contains(message, expected) {
			t.Fatalf("message does not contain %q", expected)
		}
	}
}
