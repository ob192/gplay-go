package secret

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const tok = "ya29.SECRET-TOKEN-VALUE"

func TestSecretNeverPrints(t *testing.T) {
	s := New(tok)
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%T %v"} {
		for _, v := range []any{s, &s, struct{ S Secret }{s}} {
			if out := fmt.Sprintf(verb, v); strings.Contains(out, "SECRET") {
				t.Errorf("fmt %s of %T leaked: %s", verb, v, out)
			}
		}
	}
	if got, want := s.String(), fmt.Sprintf("[redacted, %d chars]", len(tok)); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "tok", s)
	if strings.Contains(buf.String(), "SECRET") {
		t.Errorf("slog leaked: %s", buf.String())
	}
	b, _ := json.Marshal(struct{ S Secret }{s})
	if strings.Contains(string(b), "SECRET") {
		t.Errorf("json leaked: %s", b)
	}
	if s.Reveal() != tok || s.IsZero() || !(Secret{}).IsZero() {
		t.Error("Reveal/IsZero wrong")
	}
	if Redact("") != "[empty]" {
		t.Error("Redact empty")
	}
}
