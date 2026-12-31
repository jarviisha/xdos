package source

import (
	"fmt"
	"sort"
)

// registry holds every hand-written source implementation. Adding a system is
// one directory plus exactly one line here.
//
// An explicit map, not init() with blank imports: one grep answers "what can
// this build talk to", and nothing depends on import order.
var registry = map[string]func() (Source, error){
	// "erp_a": func() (Source, error) { return erpa.New(erpa.ConfigFromEnv()) },
}

// Open constructs the named source. Each implementation reads its own
// environment variables while constructing itself; there is no central
// configuration registry and no reflection.
func Open(name string) (Source, error) {
	newSrc, ok := registry[name]
	if !ok {
		return nil, fmt.Errorf("unknown source %q, registered: %v", name, Registered())
	}
	s, err := newSrc()
	if err != nil {
		return nil, fmt.Errorf("open source %q: %w", name, err)
	}
	if err := validate(s); err != nil {
		return nil, fmt.Errorf("source %q: %w", name, err)
	}
	return s, nil
}

// Registered lists the sources this build can talk to.
func Registered() []string {
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// validate refuses a source whose self-description is already wrong, before it
// writes a single row. Both failures below are invisible afterwards: a blank
// name detaches rows from their origin, and an unknown entity produces rows no
// transform will ever read.
func validate(s Source) error {
	if s.Name() == "" {
		return fmt.Errorf("empty Name()")
	}
	entities := s.Entities()
	if len(entities) == 0 {
		return fmt.Errorf("Entities() is empty, the source supplies nothing")
	}
	seen := make(map[Entity]bool, len(entities))
	for _, e := range entities {
		if !e.Known() {
			return fmt.Errorf("Entities() contains %q, outside the shared vocabulary %v", e, KnownEntities())
		}
		if seen[e] {
			return fmt.Errorf("Entities() lists %q twice", e)
		}
		seen[e] = true
	}
	return nil
}
