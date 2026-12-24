package bootstrap

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/veteranbv/sysgreet/internal/config"
)

type configYAML struct {
	Display struct {
		Hostname    bool `yaml:"hostname"`
		OS          bool `yaml:"os"`
		IPAddresses bool `yaml:"ip_addresses"`
		RemoteIP    bool `yaml:"remote_ip"`
		Uptime      bool `yaml:"uptime"`
		User        bool `yaml:"user"`
		Memory      bool `yaml:"memory"`
		Disk        bool `yaml:"disk"`
		Load        bool `yaml:"load"`
		Datetime    bool `yaml:"datetime"`
		LastLogin   bool `yaml:"last_login"`
	} `yaml:"display"`
	ASCII struct {
		Font       string `yaml:"font"`
		Color      string `yaml:"color"`
		Monochrome bool   `yaml:"monochrome"`
	} `yaml:"ascii"`
	Layout struct {
		Compact  bool     `yaml:"compact"`
		Sections []string `yaml:"sections"`
	} `yaml:"layout"`
	Network struct {
		ShowInterfaceNames bool `yaml:"show_interface_names"`
		MaxInterfaces      int  `yaml:"max_interfaces"`
	} `yaml:"network"`
	Version   string `yaml:"version"`
	CreatedAt string `yaml:"created_at"`
}

func TestBootstrapCreatesDefaultConfig(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")

	stderr := &bytes.Buffer{}
	result, err := Bootstrap(ctx, cfgPath, IO{Stderr: stderr}, Options{Interactive: true})
	if err != nil {
		t.Fatalf("Bootstrap error: %v", err)
	}
	if result.Action != ActionCreated {
		t.Fatalf("expected action %s, got %s", ActionCreated, result.Action)
	}

	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	var cfg configYAML
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("yaml.Unmarshal: %v", err)
	}

	if cfg.ASCII.Font != "ANSI Regular" {
		t.Fatalf("expected ascii.font=ANSI Regular, got %q", cfg.ASCII.Font)
	}

	if cfg.Version == "" {
		t.Fatalf("expected version field to be set")
	}
	if cfg.CreatedAt == "" {
		t.Fatalf("expected created_at field to be set")
	}
	if _, err := time.Parse(time.RFC3339, cfg.CreatedAt); err != nil {
		t.Fatalf("created_at not RFC3339: %v", err)
	}
}

func TestBootstrapWritesTOMLForTOMLPath(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")

	_, err := Bootstrap(context.Background(), cfgPath, IO{}, Options{FlagPolicy: "overwrite", Interactive: false})
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	t.Setenv("SYSGREET_CONFIG", cfgPath)
	cfg, used, err := config.Load()
	if err != nil {
		t.Fatalf("bootstrapped .toml config does not parse: %v", err)
	}
	if used != cfgPath {
		t.Fatalf("expected %s to be loaded, got %q", cfgPath, used)
	}
	if cfg.ASCII.Font != config.Default().ASCII.Font {
		t.Fatalf("bootstrapped config lost defaults: %+v", cfg.ASCII)
	}
}

func TestBootstrapPromptWithoutTerminalKeepsConfig(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("mine: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The waiting "o" must not be read as an answer.
	var log strings.Builder
	result, err := Bootstrap(context.Background(), cfgPath, IO{Stdin: strings.NewReader("o\n"), Stderr: &log}, Options{FlagPolicy: "prompt"})
	if err != nil || result.Action != ActionKept || result.Prompted {
		t.Fatalf("want the config kept without a prompt, got %+v, err %v", result, err)
	}
	if want := "keeping existing config at " + cfgPath + "\n"; !strings.HasSuffix(log.String(), want) {
		t.Errorf("log %q does not end in %q", log.String(), want)
	}
	if got, _ := os.ReadFile(cfgPath); string(got) != "mine: true\n" {
		t.Fatalf("config changed: %q", got)
	}
}

func TestBootstrapOverwriteKeepsConfigWhenBackupFails(t *testing.T) {
	// The name is valid, but too long once the backup suffix is added.
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, strings.Repeat("c", 240)+".yaml")
	if err := os.WriteFile(cfgPath, []byte("mine: true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Bootstrap(context.Background(), cfgPath, IO{}, Options{FlagPolicy: "overwrite"}); err == nil {
		t.Fatal("expected an error")
	}
	if got, _ := os.ReadFile(cfgPath); string(got) != "mine: true\n" {
		t.Fatalf("config changed: %q", got)
	}
	if got := fileNames(t, dir); len(got) != 1 {
		t.Fatalf("temp file left behind: %v", got)
	}
}

func TestBootstrapTreatsALinkToAMissingFileAsAConfig(t *testing.T) {
	tests := []struct {
		policy, log string
		kept        bool
	}{
		{"keep", "a link to a file that is missing", true},
		{"prompt", "a link to a file that is missing", true}, // no terminal to ask on
		{"overwrite", "backup: ", false},
	}
	for _, tt := range tests {
		t.Run(tt.policy, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "sysgreet.yaml")
			dir := t.TempDir()
			cfgPath := filepath.Join(dir, "config.yaml")
			if err := os.Symlink(target, cfgPath); err != nil {
				t.Skipf("cannot create links here: %v", err)
			}
			var log strings.Builder
			result, err := Bootstrap(context.Background(), cfgPath, IO{Stderr: &log}, Options{FlagPolicy: tt.policy})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(log.String(), tt.log) {
				t.Errorf("log %q does not say %q", log.String(), tt.log)
			}
			link := cfgPath
			if !tt.kept {
				link = result.BackupPath
			}
			if got, err := os.Readlink(link); err != nil || got != target {
				t.Errorf("the link is gone: %q points to %q, err %v", link, got, err)
			}
			if _, err := os.Stat(cfgPath); (err != nil) != tt.kept {
				t.Errorf("config after %s: err %v", tt.policy, err)
			}
			if _, err := os.Stat(target); err == nil {
				t.Error("the missing file was created")
			}
		})
	}
}
