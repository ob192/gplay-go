package gplay

import "testing"

func TestUserAgent(t *testing.T) {
	want := "gplay-go/" + Version
	if got := UserAgent(); got != want {
		t.Fatalf("UserAgent() = %q, want %q", got, want)
	}
}
