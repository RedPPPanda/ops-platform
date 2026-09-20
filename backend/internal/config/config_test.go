package config

import (
	"reflect"
	"testing"
)

func TestGetEnvList(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", " 10.0.0.0/8, 127.0.0.1, ,192.168.0.0/16 ")

	got := getEnvList("TRUSTED_PROXIES")
	want := []string{"10.0.0.0/8", "127.0.0.1", "192.168.0.0/16"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("getEnvList() = %#v, want %#v", got, want)
	}
}

func TestGetEnvListReturnsNilWhenUnset(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "")
	if got := getEnvList("TRUSTED_PROXIES"); got != nil {
		t.Fatalf("getEnvList() = %#v, want nil", got)
	}
}
