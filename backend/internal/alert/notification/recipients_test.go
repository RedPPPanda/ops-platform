package notification

import (
	"reflect"
	"testing"
)

func TestUsernamesFromPayloadSupportsSingleAndDigestEvents(t *testing.T) {
	payload := `{"user":"alice","owner":"-","digest":{"user":"bob","events":[{"user":"carol"},{"user":"<nil>"}]}}`
	want := []string{"alice", "bob", "carol"}
	if got := UsernamesFromPayload(payload); !reflect.DeepEqual(got, want) {
		t.Fatalf("UsernamesFromPayload() = %#v, want %#v", got, want)
	}
	if got := UsernamesFromPayload("not-json"); got != nil {
		t.Fatalf("invalid payload result = %#v, want nil", got)
	}
}

func TestUniqueNonEmptyStringsPreservesFirstOccurrence(t *testing.T) {
	want := []string{"Alice", "bob"}
	got := UniqueNonEmptyStrings([]string{" Alice ", "alice", "", "bob", "BOB"})
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("UniqueNonEmptyStrings() = %#v, want %#v", got, want)
	}
}
