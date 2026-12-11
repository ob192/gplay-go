package device

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// section is one [name] block of a properties file, before typing.
type section struct {
	name string
	line int
	kv   map[string]string
}

// SyntaxError reports a malformed line in a properties file.
type SyntaxError struct {
	Line int
	Msg  string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("device properties: line %d: %s", e.Line, e.Msg)
}

// parseSections reads an INI-style file whose sections hold Java-properties
// lines: "[name]" headers, "key=value" or "key = value" lines, "#" or "!"
// comments, backslash escapes and backslash line continuations.
func parseSections(r io.Reader) ([]*section, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024) // Features lines are long

	var (
		out     []*section
		cur     *section
		seen    = map[string]int{}
		lineNo  int
		pending strings.Builder // logical line built from continuations
		startNo int
	)

	for sc.Scan() {
		lineNo++
		raw := sc.Text()
		if lineNo == 1 {
			raw = strings.TrimPrefix(raw, "\ufeff")
		}

		if pending.Len() == 0 {
			startNo = lineNo
			trimmed := strings.TrimSpace(raw)
			if trimmed == "" || trimmed[0] == '#' || trimmed[0] == '!' {
				continue
			}
			if trimmed[0] == '[' {
				if !strings.HasSuffix(trimmed, "]") {
					return nil, &SyntaxError{lineNo, "unterminated section header"}
				}
				name := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
				if name == "" {
					return nil, &SyntaxError{lineNo, "empty section name"}
				}
				if prev, dup := seen[name]; dup {
					return nil, &SyntaxError{lineNo, fmt.Sprintf("section %q already defined on line %d", name, prev)}
				}
				seen[name] = lineNo
				cur = &section{name: name, line: lineNo, kv: map[string]string{}}
				out = append(out, cur)
				continue
			}
			raw = strings.TrimLeft(raw, " \t\f")
		} else {
			// Leading whitespace of a continuation line is not part of the value.
			raw = strings.TrimLeft(raw, " \t\f")
		}

		if endsWithContinuation(raw) {
			pending.WriteString(raw[:len(raw)-1])
			continue
		}
		pending.WriteString(raw)
		logical := pending.String()
		pending.Reset()

		if cur == nil {
			return nil, &SyntaxError{startNo, "key outside of any [section]"}
		}
		key, value, err := splitKeyValue(logical)
		if err != nil {
			return nil, &SyntaxError{startNo, err.Error()}
		}
		cur.kv[key] = value
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("device properties: read: %w", err)
	}
	if pending.Len() > 0 {
		return nil, &SyntaxError{startNo, "file ends inside a line continuation"}
	}
	return out, nil
}

// endsWithContinuation reports whether s ends with an odd number of backslashes.
func endsWithContinuation(s string) bool {
	n := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n%2 == 1
}

// splitKeyValue splits at the first unescaped '=' or ':' (whitespace around it
// is ignored) and unescapes both sides.
func splitKeyValue(s string) (string, string, error) {
	sep := -1
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++ // skip the escaped character
			continue
		}
		if s[i] == '=' || s[i] == ':' {
			sep = i
			break
		}
	}
	if sep < 0 {
		return "", "", fmt.Errorf("expected key=value")
	}
	key, err := unescape(strings.TrimRight(s[:sep], " \t\f"))
	if err != nil {
		return "", "", err
	}
	if key == "" {
		return "", "", fmt.Errorf("empty key")
	}
	value, err := unescape(strings.TrimLeft(s[sep+1:], " \t\f"))
	if err != nil {
		return "", "", fmt.Errorf("key %q: %w", key, err)
	}
	return key, value, nil
}

// unescape applies Java-properties escapes: \t \n \r \f \uXXXX, and a
// backslash before any other character yields that character.
func unescape(s string) (string, error) {
	if !strings.Contains(s, `\`) {
		return s, nil
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' {
			b.WriteByte(c)
			continue
		}
		i++
		if i >= len(s) {
			break // a lone trailing backslash is dropped
		}
		switch s[i] {
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 'f':
			b.WriteByte('\f')
		case 'u':
			if i+5 > len(s) {
				return "", fmt.Errorf(`truncated \u escape`)
			}
			r, err := strconv.ParseUint(s[i+1:i+5], 16, 16)
			if err != nil {
				return "", fmt.Errorf(`invalid \u escape %q`, s[i+1:i+5])
			}
			b.WriteRune(rune(r))
			i += 4
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String(), nil
}
