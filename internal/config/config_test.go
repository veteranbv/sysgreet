package config

import (
	"bytes"
	"log"
	os "os"
	"path/filepath"
	"strings"
	testing "testing"
)

func TestLoad_DefaultsWhenNoFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, path, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if path != "" {
		t.Fatalf("expected no config path, got %q", path)
	}
	def := Default()
	if cfg.Layout.Compact != def.Layout.Compact || len(cfg.Layout.Sections) != len(def.Layout.Sections) {
		t.Fatalf("expected defaults, got %+v", cfg)
	}
	if cfg.ASCII.Font != "ANSI Regular" {
		t.Fatalf("expected ANSI Regular font by default, got %s", cfg.ASCII.Font)
	}
	if cfg.Version != SchemaVersion {
		t.Fatalf("expected schema version %s, got %s", SchemaVersion, cfg.Version)
	}
	if cfg.CreatedAt != "" {
		t.Fatalf("expected empty created_at for in-memory defaults, got %q", cfg.CreatedAt)
	}
}

func TestLoad_YAMLOverrides(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	cfgDir := dir + "/.config/sysgreet"
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	content := []byte(`display:
  hostname: false
ascii:
  font: "standard"
network:
  max_interfaces: 1
version: v42
created_at: 2024-01-01T00:00:00Z
`)
	if err := os.WriteFile(cfgDir+"/config.yaml", content, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, used, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if used == "" {
		t.Fatalf("expected config path to be returned")
	}
	if cfg.Display.Hostname {
		t.Fatalf("expected hostname disabled")
	}
	if cfg.ASCII.Font != "standard" {
		t.Fatalf("expected font override, got %s", cfg.ASCII.Font)
	}
	if cfg.Network.MaxInterfaces != 1 {
		t.Fatalf("expected max interfaces 1, got %d", cfg.Network.MaxInterfaces)
	}
	if cfg.Version != "v42" {
		t.Fatalf("expected version v42, got %s", cfg.Version)
	}
	if cfg.CreatedAt != "2024-01-01T00:00:00Z" {
		t.Fatalf("expected created_at preserved, got %s", cfg.CreatedAt)
	}
}

func TestLoad_EnvOverrides(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("SYSGREET_DISPLAY_REMOTE_IP", "false")
	t.Setenv("SYSGREET_LAYOUT_SECTIONS", "header,resources")
	t.Setenv("SYSGREET_NETWORK_MAX_INTERFACES", "5")

	cfg, _, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Display.RemoteIP {
		t.Fatalf("env override for remote ip failed")
	}
	if len(cfg.Layout.Sections) != 2 || cfg.Layout.Sections[1] != "resources" {
		t.Fatalf("layout sections override failed: %+v", cfg.Layout.Sections)
	}
	if cfg.Network.MaxInterfaces != 5 {
		t.Fatalf("expected max interfaces 5, got %d", cfg.Network.MaxInterfaces)
	}
}

func TestDefaultSectionsOrder(t *testing.T) {
	cfg := Default()
	if len(cfg.Layout.Sections) == 0 {
		t.Fatalf("expected default sections")
	}
	if cfg.Layout.Sections[0] != "header" {
		t.Fatalf("expected header first, got %s", cfg.Layout.Sections[0])
	}
}

func TestDefaultWritePathUsesEnv(t *testing.T) {
	dir := t.TempDir()
	custom := filepath.Join(dir, "custom.yaml")
	t.Setenv("SYSGREET_CONFIG", custom)
	got := DefaultWritePath()
	if got != custom {
		t.Fatalf("expected %s, got %s", custom, got)
	}
}

func TestDefaultWritePathFallsBackToHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("SYSGREET_CONFIG", "")
	got := DefaultWritePath()
	expected := filepath.Join(dir, ".config", "sysgreet", "config.yaml")
	if got != expected {
		t.Fatalf("expected %s, got %s", expected, got)
	}
}

// --init-config writes to DefaultWritePath. If that is not the file Load
// reads, the new config silently replaces the one in use.
func TestDefaultWritePathIsTheConfigInUse(t *testing.T) {
	const yamlFont, tomlFont = "ascii:\n  font: slant\n", "[ascii]\nfont = \"slant\"\n"
	tests := []struct {
		name  string
		files map[string]string
		dirs  []string
		want  string
	}{
		{name: "config.yaml", files: map[string]string{".config/sysgreet/config.yaml": yamlFont}, want: ".config/sysgreet/config.yaml"},
		{name: "config.yml", files: map[string]string{".config/sysgreet/config.yml": yamlFont}, want: ".config/sysgreet/config.yml"},
		{name: "config.toml", files: map[string]string{".config/sysgreet/config.toml": tomlFont}, want: ".config/sysgreet/config.toml"},
		{name: "dotfile yaml", files: map[string]string{".sysgreet.yaml": yamlFont}, want: ".sysgreet.yaml"},
		{name: "dotfile yml", files: map[string]string{".sysgreet.yml": yamlFont}, want: ".sysgreet.yml"},
		{name: "dotfile toml", files: map[string]string{".sysgreet.toml": tomlFont}, want: ".sysgreet.toml"},
		{
			name:  "first of two",
			files: map[string]string{".config/sysgreet/config.toml": tomlFont, ".sysgreet.yaml": yamlFont},
			want:  ".config/sysgreet/config.toml",
		},
		{
			name:  "a directory is not a config",
			files: map[string]string{".sysgreet.yaml": yamlFont},
			dirs:  []string{".config/sysgreet/config.yaml"},
			want:  ".sysgreet.yaml",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("SYSGREET_CONFIG", "")
			for _, dir := range append(tt.dirs, ".config/sysgreet") {
				if err := os.MkdirAll(filepath.Join(home, dir), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			for rel, content := range tt.files {
				if err := os.WriteFile(filepath.Join(home, rel), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			want := filepath.Join(home, tt.want)
			if cfg, used, err := Load(); err != nil || used != want || cfg.ASCII.Font != "slant" {
				t.Fatalf("Load() used %q with font %q, err %v; want %q", used, cfg.ASCII.Font, err, want)
			}
			if got := DefaultWritePath(); got != want {
				t.Fatalf("DefaultWritePath() = %q, want the config in use, %q", got, want)
			}
		})
	}
}

func TestDefaultWritePathFindsALinkToAMissingFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SYSGREET_CONFIG", "")
	for _, name := range []string{".sysgreet.yaml", ".sysgreet.yml"} {
		if err := os.Symlink(filepath.Join(home, "missing", name), filepath.Join(home, name)); err != nil {
			t.Skipf("cannot create links here: %v", err)
		}
	}
	if got, want := DefaultWritePath(), filepath.Join(home, ".sysgreet.yaml"); got != want {
		t.Fatalf("DefaultWritePath() = %q, want the first link, %q", got, want)
	}

	// A config that Load can read comes before any broken link.
	want := filepath.Join(home, ".sysgreet.toml")
	if err := os.WriteFile(want, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := DefaultWritePath(); got != want {
		t.Fatalf("DefaultWritePath() = %q, want the config in use, %q", got, want)
	}
}

func TestLoad_MaxWidthFromYAML(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	cfgDir := dir + "/.config/sysgreet"
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	content := []byte(`layout:
  max_width: 100
`)
	if err := os.WriteFile(cfgDir+"/config.yaml", content, 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}

	cfg, _, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Layout.MaxWidth != 100 {
		t.Fatalf("expected max_width 100, got %d", cfg.Layout.MaxWidth)
	}
}

func TestLoad_MaxWidthFromEnv(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("SYSGREET_LAYOUT_MAX_WIDTH", "90")

	cfg, _, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Layout.MaxWidth != 90 {
		t.Fatalf("expected max_width 90 from env, got %d", cfg.Layout.MaxWidth)
	}
}

func TestLoad_MaxWidthRejectsNegative(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("SYSGREET_LAYOUT_MAX_WIDTH", "-5")

	cfg, _, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Layout.MaxWidth != 0 {
		t.Fatalf("negative max_width should be ignored, got %d", cfg.Layout.MaxWidth)
	}
}

func TestLoad_ExplicitConfigPathIsExclusive(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	cfgDir := dir + "/.config/sysgreet"
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	// A default-path config that must NOT be picked up when an explicit
	// path is requested but missing.
	decoy := []byte("ascii:\n  font: \"slant\"\n")
	if err := os.WriteFile(cfgDir+"/config.yaml", decoy, 0o644); err != nil {
		t.Fatalf("write decoy config: %v", err)
	}
	t.Setenv("SYSGREET_CONFIG", dir+"/does-not-exist.yaml")

	cfg, used, err := Load()
	if err == nil || !strings.HasSuffix(err.Error(), "does-not-exist.yaml: no such file") {
		t.Fatalf("a missing explicit path should warn, got %v", err)
	}
	if used != "" {
		t.Fatalf("no config should have been loaded, got %q", used)
	}
	if cfg.ASCII.Font != Default().ASCII.Font {
		t.Fatalf("expected built-in defaults, got font %q from decoy config", cfg.ASCII.Font)
	}
}

func TestLoad_BrokenFileFallsBackToDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	path := dir + "/broken.yaml"
	if err := os.WriteFile(path, []byte("ascii: [oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SYSGREET_CONFIG", path)
	t.Setenv("SYSGREET_DISPLAY_MEMORY", "false")

	cfg, used, err := Load()
	if err == nil {
		t.Fatal("expected the parse error to be reported")
	}
	if used != "" {
		t.Fatalf("a broken file must not be reported as used, got %q", used)
	}
	if cfg.ASCII.Font != Default().ASCII.Font {
		t.Fatalf("expected defaults, got font %q", cfg.ASCII.Font)
	}
	if cfg.Display.Memory {
		t.Fatal("env overrides must still apply when the file is broken")
	}
}

func writeConfig(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SYSGREET_CONFIG", path)
	return path
}

func TestLoad_ErrorsNameEveryLine(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"type.yaml":   {"layout:\n  max_width: wide\ndisplay:\n  memory: maybe\n", "parse yaml config: line 2: cannot unmarshal !!str `wide` into int; line 4: cannot unmarshal !!str `maybe` into bool"},
		"type.toml":   {"[display]\nmemory = \"maybe\"\n", "parse toml config: line 2: "},
		"syntax.toml": {"[display]\nos = true\nmemory =\n", "parse toml config: line 3: "},
	} {
		path := writeConfig(t, name, tc.body)
		_, _, err := Load()
		if err == nil || !strings.HasPrefix(err.Error(), path+": "+tc.want) {
			t.Errorf("%s: error = %v, want %q", name, err, tc.want)
		}
	}
}

func TestLoad_AcceptsAByteOrderMark(t *testing.T) {
	for name, body := range map[string]string{
		"config.toml": "\xef\xbb\xbf[display]\nmemory = false\n",
		"config.yaml": "\xef\xbb\xbfdisplay:\n  memory: false\n",
	} {
		path := writeConfig(t, name, body)
		cfg, used, err := Load()
		if err != nil || used != path || cfg.Display.Memory {
			t.Errorf("%s: used %q, memory %t, error %v; want the file to be read", name, used, cfg.Display.Memory, err)
		}
	}
}

func TestLoad_ListsUnknownKeysForDebugging(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(os.Stderr); log.SetFlags(log.LstdFlags) })

	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"typo.yaml": {"display:\n  memmory: false\n  os: false\ntheme: red\n", []string{"line 2: unknown key memmory", "line 4: unknown key theme"}},
		"typo.toml": {"\xef\xbb\xbftheme = 1\n[display]\nmemmory = false\nos = false\n", []string{"line 1: unknown key theme", "line 3: unknown key display.memmory"}},
		"good.yaml": {"display:\n  os: false\n", nil},
		"good.toml": {"[display]\nos = false\n", nil},
	} {
		path := writeConfig(t, name, tc.body)
		for debug, want := range map[string][]string{"": nil, "1": tc.want} {
			logged.Reset()
			t.Setenv("SYSGREET_DEBUG", debug)
			cfg, _, err := Load()
			if err != nil || cfg.Display.OS {
				t.Errorf("%s: os %t, error %v; the known keys should still work", name, cfg.Display.OS, err)
			}
			text := ""
			for _, problem := range want {
				text += "sysgreet config: " + path + ": " + problem + "\n"
			}
			if logged.String() != text {
				t.Errorf("%s with SYSGREET_DEBUG=%q logs %q, want %q", name, debug, logged.String(), text)
			}
		}
	}
}

func TestLoad_SectionNames(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(os.Stderr); log.SetFlags(log.LstdFlags) })

	writeConfig(t, "config.yaml", "layout:\n  sections: [Header, SYSTEM, \" network\", weather]\n")
	for debug, want := range map[string]string{"": "", "1": "sysgreet config: unknown section \"weather\"\n"} {
		logged.Reset()
		t.Setenv("SYSGREET_DEBUG", debug)
		cfg, _, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(cfg.Layout.Sections, ","); got != "header,system,network,weather" {
			t.Errorf("sections %q", got)
		}
		if logged.String() != want {
			t.Errorf("with SYSGREET_DEBUG=%q logs %q, want %q", debug, logged.String(), want)
		}
	}

	t.Setenv("SYSGREET_LAYOUT_SECTIONS", "Resources, system")
	if cfg, _, _ := Load(); strings.Join(cfg.Layout.Sections, ",") != "resources,system" {
		t.Errorf("sections from the environment: %q", cfg.Layout.Sections)
	}
}

func TestDefaultPathsAreNotExpanded(t *testing.T) {
	home := filepath.Join(t.TempDir(), "we$ird")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SYSGREET_CONFIG", "")
	want := filepath.Join(home, ".config", "sysgreet", "config.yaml")
	if got := DefaultWritePath(); got != want {
		t.Errorf("a new config goes to %q, want %q", got, want)
	}
	if err := os.MkdirAll(filepath.Dir(want), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, used, err := Load(); used != want || err != nil {
		t.Errorf("Load() used %q, err %v; want %q", used, err, want)
	}
	if got := DefaultWritePath(); got != want {
		t.Errorf("DefaultWritePath() = %q, want the config in use, %q", got, want)
	}
}

func TestExampleConfigsHaveNoUnknownKeys(t *testing.T) {
	for _, name := range []string{"example.yaml", "example.toml"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "configs", name))
		if err != nil {
			t.Fatal(err)
		}
		if problems := unknownKeys(filepath.Ext(name), data); len(problems) > 0 {
			t.Errorf("%s: %q", name, problems)
		}
	}
}

func TestLoad_InvalidEnvBoolIsIgnored(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("SYSGREET_DISPLAY_MEMORY", "ture")

	cfg, _, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Display.Memory {
		t.Fatal("a typo in a boolean env var must not flip the setting off")
	}
}

func TestLoad_ExplicitDirectoryWarns(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("SYSGREET_CONFIG", dir)

	cfg, _, err := Load()
	if err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Fatalf("an explicit config path that is a directory should warn, got %v", err)
	}
	if cfg.ASCII.Font != Default().ASCII.Font {
		t.Fatal("expected defaults")
	}
}

func TestLoad_NoHomeReadsNothingRelative(t *testing.T) {
	cwd := t.TempDir()
	if err := os.MkdirAll(cwd+"/.config/sysgreet", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cwd+"/.config/sysgreet/config.yaml", []byte("ascii:\n  font: \"slant\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(cwd)
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	t.Setenv("SYSGREET_CONFIG", "")

	cfg, used, _ := Load()
	if used != "" || cfg.ASCII.Font == "slant" {
		t.Fatalf("without a home directory no relative config may be read, used %q", used)
	}
}

func TestLoad_ColorReplacesTheGradientBeforeIt(t *testing.T) {
	standard := strings.Join(Default().ASCII.Gradient, ",")
	cases := []struct {
		name, file, env         string
		wantColor, wantGradient string
	}{
		{"nothing set", "", "", "", standard},
		{"color in the file", "color: red", "", "red", ""},
		{"color and an empty gradient", "color: red\n  gradient: []", "", "red", ""},
		{"gradient next to the color wins", "color: red\n  gradient: [green, blue]", "", "red", "green,blue"},
		{"only an empty gradient", "gradient: []", "", "", standard},
		{"empty color", "color: ''", "", "", standard},
		{"environment", "", "red", "red", ""},
		{"environment over a gradient in the file", "gradient: [green, blue]", "red", "red", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("SYSGREET_ASCII_COLOR", tc.env)
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte("ascii:\n  font: standard\n  "+tc.file+"\n"), 0o600); err != nil {
				t.Fatalf("write config: %v", err)
			}
			t.Setenv("SYSGREET_CONFIG", path)
			cfg, _, err := Load()
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			if got := strings.Join(cfg.ASCII.Gradient, ","); cfg.ASCII.Color != tc.wantColor || got != tc.wantGradient {
				t.Errorf("color %q, gradient %q, want %q and %q", cfg.ASCII.Color, got, tc.wantColor, tc.wantGradient)
			}
		})
	}
}
