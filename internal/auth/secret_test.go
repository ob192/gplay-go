package auth

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestSecretNeverPrints(t *testing.T) {
	s := NewSecret(testAuth)
	tokens := &Tokens{Email: "x", AASToken: NewSecret(testAAS), AuthToken: s, AuthExpiry: time.Unix(1, 0)}
	values := []any{
		s, &s,
		tokens, *tokens,
		&AASResult{AASToken: NewSecret(testAAS)},
		&AuthResult{AuthToken: s},
		AuthRequest{AASToken: NewSecret(testAAS)},
	}
	verbs := []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d", "%T %v"}
	for _, v := range values {
		for _, verb := range verbs {
			assertNoSecrets(t, fmt.Sprintf("fmt %s of %T", verb, v), fmt.Sprintf(verb, v))
		}
	}

	if got, want := s.String(), fmt.Sprintf("[redacted, %d chars]", len(testAuth)); got != want {
		t.Errorf("String() = %q", got)
	}
	if got := (Secret{}).String(); got != "[empty]" {
		t.Errorf("empty String() = %q", got)
	}
	if s.Reveal() != testAuth {
		t.Error("Reveal must return the value")
	}
}

func TestSecretInLogs(t *testing.T) {
	for name, newHandler := range map[string]func(*bytes.Buffer) slog.Handler{
		"text": func(b *bytes.Buffer) slog.Handler { return slog.NewTextHandler(b, nil) },
		"json": func(b *bytes.Buffer) slog.Handler { return slog.NewJSONHandler(b, nil) },
	} {
		var buf bytes.Buffer
		log := slog.New(newHandler(&buf))
		log.Info("login", "aas", NewSecret(testAAS), "auth", NewSecret(testAuth))
		log.Info("tokens", "t", &Tokens{AASToken: NewSecret(testAAS), AuthToken: NewSecret(testAuth)})
		log.Info("group", slog.Group("g", "s", NewSecret(testAuth)))
		assertNoSecrets(t, name+" log", buf.String())
		if !strings.Contains(buf.String(), "redacted") {
			t.Errorf("%s log should show the redacted marker: %s", name, buf.String())
		}
	}
}

func TestSecretInJSON(t *testing.T) {
	raw, err := json.Marshal(&Tokens{AASToken: NewSecret(testAAS), AuthToken: NewSecret(testAuth)})
	if err != nil {
		t.Fatal(err)
	}
	assertNoSecrets(t, "json.Marshal", string(raw))
}
