// Package secret wraps tokens so they cannot be printed or logged by accident.
//
// Module: leaf. Depends on nothing else in this repository.
// API: Secret, New, Redact.
package secret

import (
	"fmt"
	"log/slog"
)

// Secret holds a token. Every way of printing it (fmt verbs, slog, %#v)
// shows a redacted form; only Reveal returns the value. Its field is
// unexported, so encoding/json and similar encoders see nothing.
type Secret struct{ v string }

// New wraps a token.
func New(v string) Secret { return Secret{v: v} }

// Reveal returns the token. Call it only where the value is sent or stored.
func (s Secret) Reveal() string { return s.v }

// IsZero reports whether no token is held.
func (s Secret) IsZero() bool { return s.v == "" }

// String returns the redacted form.
func (s Secret) String() string { return Redact(s.v) }

// GoString makes %#v redacted too.
func (s Secret) GoString() string { return "secret.Secret(" + Redact(s.v) + ")" }

// Format makes every fmt verb, including %q and %x, print the redacted form.
func (s Secret) Format(f fmt.State, verb rune) {
	switch verb {
	case 'q':
		fmt.Fprintf(f, "%q", Redact(s.v))
	case 'v':
		if f.Flag('#') {
			_, _ = f.Write([]byte(s.GoString()))
			return
		}
		_, _ = f.Write([]byte(Redact(s.v)))
	default:
		_, _ = f.Write([]byte(Redact(s.v)))
	}
}

// LogValue makes slog print the redacted form.
func (s Secret) LogValue() slog.Value { return slog.StringValue(Redact(s.v)) }

// Redact shows that a value is present and how long it is, without any of
// its characters: "[redacted, 223 chars]".
func Redact(v string) string {
	if v == "" {
		return "[empty]"
	}
	return fmt.Sprintf("[redacted, %d chars]", len(v))
}
