// Package config loads mugo's optional YAML config file, which maps named
// host groups to a list of hostnames, selected on the command line via
// --group.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config maps a group name to its list of hosts, as loaded from a YAML file
// of the form:
//
//	prod:
//	  - web1.prod.example.com
//	  - web2.prod.example.com
//	staging:
//	  - web1.staging.example.com
type Config map[string][]string

// Load reads and parses the YAML config file at path.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("config file %s does not exist", path)
		}
		return nil, fmt.Errorf("reading config file %s: %w", path, err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing config file %s: %w", path, err)
	}
	return cfg, nil
}

// DefaultPath returns the default config file location, ~/.mugo.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving home directory: %w", err)
	}
	return filepath.Join(home, ".mugo"), nil
}

// Group returns the hosts for the named group (exact, case-sensitive
// match). If the group does not exist, the returned error lists the
// available group names, sorted, so the user can see what's actually
// defined instead of guessing.
func (c Config) Group(name string) ([]string, error) {
	hosts, ok := c[name]
	if !ok {
		names := make([]string, 0, len(c))
		for n := range c {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("group %q not found (available groups: %s)", name, joinOrNone(names))
	}
	return hosts, nil
}

func joinOrNone(names []string) string {
	if len(names) == 0 {
		return "none defined"
	}
	return strings.Join(names, ", ")
}
