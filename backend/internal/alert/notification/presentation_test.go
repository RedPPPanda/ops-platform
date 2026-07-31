package notification

import "testing"

func TestPayloadSubjectPrecedenceAndDigestFallback(t *testing.T) {
	if got := PayloadSubject(" configured ", `{"title":"payload"}`, 512); got != "configured" {
		t.Fatalf("explicit subject = %q", got)
	}
	payload := `{"digest":{"severity":"critical","rule_name":"Job idle"}}`
	if got := PayloadSubject("", payload, 512); got != "【critical】Job idle" {
		t.Fatalf("digest subject = %q", got)
	}
}

func TestPayloadTextSupportsNestedContentAndDigestFallback(t *testing.T) {
	if got := PayloadText(`{"content":{"text":"hello"}}`); got != "hello" {
		t.Fatalf("nested content = %q", got)
	}
	payload := `{"digest":{"events":[{"job_id":"42","rule_name":"idle","message":"low usage"}]}}`
	if got := PayloadText(payload); got != "42 idle low usage" {
		t.Fatalf("digest text = %q", got)
	}
}

func TestNotificationAddressAndWebhookMasking(t *testing.T) {
	if got := MaskAddresses([]string{"alice@example.com", " b@example.com "}); got != "al***@example.com,b@example.com" {
		t.Fatalf("masked addresses = %q", got)
	}
	if got := MaskWebhookURL("https://example.com/hooks/1234567890abcdef"); got != "https://example.com/hooks/1234***cdef" {
		t.Fatalf("masked webhook = %q", got)
	}
}

func TestTruncateTextRetainsExistingByteLimit(t *testing.T) {
	if got := TruncateText("abcdef", 4); got != "abcd" {
		t.Fatalf("truncated text = %q", got)
	}
	if got := TruncateText("超算中心", 5); got != "超" {
		t.Fatalf("truncation split a UTF-8 character: %q", got)
	}
}
