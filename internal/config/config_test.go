package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTempConfig(t *testing.T, contents string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, ".mugo")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("writing temp config: %v", err)
	}
	return path
}

func TestLoad_ValidYAML(t *testing.T) {
	path := writeTempConfig(t, "prod:\n  - web1.prod.example.com\n  - web2.prod.example.com\nstaging:\n  - web1.staging.example.com\n")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg["prod"]) != 2 || len(cfg["staging"]) != 1 {
		t.Errorf("cfg = %v, want prod:2 staging:1", cfg)
	}
}

func TestLoad_MissingFile(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "nope"))
	if err == nil {
		t.Fatal("expected error for missing file")
	}
	if !strings.Contains(err.Error(), "does not exist") {
		t.Errorf("err = %q, want it to mention the file does not exist", err)
	}
}

func TestLoad_MalformedYAML(t *testing.T) {
	path := writeTempConfig(t, "prod: [this is not: valid yaml\n")
	_, err := Load(path)
	if err == nil {
		t.Fatal("expected error for malformed YAML")
	}
	if !strings.Contains(err.Error(), "parsing config file") {
		t.Errorf("err = %q, want it to mention parsing failure", err)
	}
}

func TestGroup_Found(t *testing.T) {
	cfg := Config{"prod": {"h1", "h2"}}
	hosts, err := cfg.Group("prod")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(hosts) != 2 {
		t.Errorf("hosts = %v, want 2 entries", hosts)
	}
}

func TestGroup_NotFoundListsAvailableGroups(t *testing.T) {
	cfg := Config{"prod": {"h1"}, "staging": {"h2"}}
	_, err := cfg.Group("qa")
	if err == nil {
		t.Fatal("expected error for missing group")
	}
	for _, want := range []string{"qa", "prod", "staging"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to mention %q", err, want)
		}
	}
}

func TestGroup_CaseSensitive(t *testing.T) {
	cfg := Config{"prod": {"h1"}}
	if _, err := cfg.Group("Prod"); err == nil {
		t.Error("expected error: group lookup should be case-sensitive")
	}
}

func TestGroup_NoGroupsDefined(t *testing.T) {
	cfg := Config{}
	_, err := cfg.Group("prod")
	if err == nil || !strings.Contains(err.Error(), "none defined") {
		t.Errorf("err = %v, want it to say no groups are defined", err)
	}
}

func TestDefaultPath(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	path, err := DefaultPath()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := filepath.Join(tmp, ".mugo")
	if path != want {
		t.Errorf("DefaultPath() = %q, want %q", path, want)
	}
}
