package device

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

// DefaultName is the profile used when none is chosen. It matches apkeep's
// default (see apkeep's Google Play usage doc).
const DefaultName = "px_9a"

//go:embed data/device.properties
var embedded string

// Set is a collection of validated profiles, in file order.
type Set struct {
	order    []string
	profiles map[string]*Profile
}

// Parse reads a properties file and validates every profile in it.
// The first invalid profile fails the whole file.
func Parse(r io.Reader) (*Set, error) {
	sections, err := parseSections(r)
	if err != nil {
		return nil, err
	}
	if len(sections) == 0 {
		return nil, fmt.Errorf("device properties: no [profile] sections found")
	}
	s := &Set{profiles: make(map[string]*Profile, len(sections))}
	for _, sec := range sections {
		p, err := fromSection(sec)
		if err != nil {
			return nil, err
		}
		s.order = append(s.order, p.Name)
		s.profiles[p.Name] = p
	}
	return s, nil
}

// LoadFile parses the properties file at path.
func LoadFile(path string) (*Set, error) {
	f, err := os.Open(path) //nolint:gosec // the caller chooses which properties file to load
	if err != nil {
		return nil, fmt.Errorf("device properties: %w", err)
	}
	defer func() { _ = f.Close() }()
	s, err := Parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

var defaultSet = sync.OnceValues(func() (*Set, error) {
	return Parse(strings.NewReader(embedded))
})

// Embedded returns the built-in profile set. It is parsed once.
func Embedded() (*Set, error) { return defaultSet() }

// Default returns a copy of the built-in DefaultName profile.
func Default() (*Profile, error) {
	s, err := Embedded()
	if err != nil {
		return nil, err
	}
	return s.Get(DefaultName)
}

// Get returns a copy of the named profile.
func (s *Set) Get(name string) (*Profile, error) {
	p, ok := s.profiles[name]
	if !ok {
		return nil, fmt.Errorf("%w %q (have: %s)", ErrUnknownProfile, name, strings.Join(s.order, ", "))
	}
	return p.Clone(), nil
}

// Names lists profile names in file order.
func (s *Set) Names() []string { return append([]string(nil), s.order...) }

// Len reports how many profiles the set holds.
func (s *Set) Len() int { return len(s.order) }
