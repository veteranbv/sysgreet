package config

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"gopkg.in/yaml.v3"
)

const extTOML = ".toml"

var (
	errUnsupportedFormat = errors.New("unsupported config format")
)

// Load returns the merged configuration and the path that was used.
//
// It always returns a usable configuration: defaults plus environment
// overrides at minimum. When the config file cannot be read or parsed, the
// file is skipped and the error is returned alongside the defaults, so a
// typo in the config degrades the banner instead of breaking a login.
func Load() (Config, string, error) {
	cfg := Default()
	candidatePaths := defaultConfigPaths()

	// An explicit config path (--config or SYSGREET_CONFIG) is exclusive:
	// if that file is absent we fall back to built-in defaults, never to a
	// different config file the user didn't ask for.
	explicit := false
	if custom := os.Getenv("SYSGREET_CONFIG"); custom != "" {
		candidatePaths = []string{expandPath(custom)}
		explicit = true
	}

	var usedPath string
	var loadErr error
	for _, path := range candidatePaths {
		if path == "" {
			continue
		}
		info, err := os.Stat(path) //nolint:gosec // G703: the path is the user's own config, chosen by them
		if err == nil && info.IsDir() {
			err = errors.New("is a directory")
		}
		if err != nil {
			// A missing default path is normal; a path the user named that
			// cannot be used deserves a warning.
			if explicit {
				if errors.Is(err, os.ErrNotExist) {
					err = errors.New("no such file")
				}
				loadErr = fmt.Errorf("%s: %w", path, err)
				break
			}
			continue
		}
		raw, err := readRaw(path)
		if err != nil {
			loadErr = fmt.Errorf("%s: %w", path, err)
			break
		}
		mergeConfig(&cfg, raw)
		usedPath = path
		break
	}

	applyEnvOverrides(&cfg)
	cfg.Layout.Sections = sectionNames(cfg.Layout.Sections)
	return cfg, usedPath, loadErr
}

func readRaw(path string) (rawConfig, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G703: the path is the user's own config, chosen by them
	if err != nil {
		return rawConfig{}, fmt.Errorf("read config: %w", err)
	}
	raw, err := parseRaw(filepath.Ext(path), data)
	if err == nil && os.Getenv("SYSGREET_DEBUG") != "" {
		for _, problem := range unknownKeys(filepath.Ext(path), data) {
			log.Printf("sysgreet config: %s: %s", path, problem) //nolint:gosec // G706: the path and keys are from the user's own config
		}
	}
	return raw, err
}

func parseRaw(ext string, data []byte) (rawConfig, error) {
	var raw rawConfig
	// Some Windows editors start a file with a byte order mark, which TOML does not allow.
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	switch strings.ToLower(ext) {
	case ".yaml", ".yml":
		if err := yaml.Unmarshal(data, &raw); err != nil {
			// This error puts each problem on a line of its own.
			if typeErr := (*yaml.TypeError)(nil); errors.As(err, &typeErr) {
				err = errors.New(strings.Join(typeErr.Errors, "; "))
			}
			return raw, fmt.Errorf("parse yaml config: %w", err)
		}
	case extTOML:
		if err := toml.Unmarshal(data, &raw); err != nil {
			if decodeErr := (*toml.DecodeError)(nil); errors.As(err, &decodeErr) {
				line, _ := decodeErr.Position()
				err = fmt.Errorf("line %d: %w", line, err)
			}
			return raw, fmt.Errorf("parse toml config: %w", err)
		}
	default:
		return raw, errUnsupportedFormat
	}
	return raw, nil
}

// unknownKeys lists the keys that have no effect, such as a misspelled one. A normal run says
// nothing about them, because a config can be shared with a newer version that knows more keys.
func unknownKeys(ext string, data []byte) []string {
	var raw rawConfig
	var problems []string
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if strings.ToLower(ext) == extTOML {
		err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&raw)
		if missing := (*toml.StrictMissingError)(nil); errors.As(err, &missing) {
			for _, e := range missing.Errors {
				line, _ := e.Position()
				problems = append(problems, fmt.Sprintf("line %d: unknown key %s", line, strings.Join(e.Key(), ".")))
			}
		}
		return problems
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if typeErr := (*yaml.TypeError)(nil); errors.As(decoder.Decode(&raw), &typeErr) {
		for _, e := range typeErr.Errors {
			// "line 3: field memmory not found in type config.rawDisplay"
			problem, _, _ := strings.Cut(e, " not found in type ")
			problems = append(problems, strings.Replace(problem, ": field ", ": unknown key ", 1))
		}
	}
	return problems
}

// SupportedPath reports whether path has an extension Load can parse.
func SupportedPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml", extTOML:
		return true
	}
	return false
}

func defaultConfigPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		// Without a home directory these would be relative paths, quietly
		// reading or writing config in whatever directory we run from.
		return nil
	}
	return []string{
		filepath.Join(home, ".config", "sysgreet", "config.yaml"),
		filepath.Join(home, ".config", "sysgreet", "config.yml"),
		filepath.Join(home, ".config", "sysgreet", "config.toml"),
		filepath.Join(home, ".sysgreet.yaml"),
		filepath.Join(home, ".sysgreet.yml"),
		filepath.Join(home, ".sysgreet.toml"),
	}
}

// DefaultWritePath returns where a starter config belongs: the explicit path
// if there is one, else the config Load would read, else a link whose target
// is missing, else the first default path. Load stops at the first file it
// finds, so writing to an earlier path would silently replace a config the
// user already has. It returns "" when there is no home directory to write to.
func DefaultWritePath() string {
	if custom := os.Getenv("SYSGREET_CONFIG"); custom != "" {
		return expandPath(custom)
	}
	candidates := defaultConfigPaths()
	brokenLink := ""
	for _, path := range candidates {
		info, err := os.Stat(path)
		if err == nil && !info.IsDir() {
			return path
		}
		if errors.Is(err, os.ErrNotExist) && brokenLink == "" {
			if _, err := os.Lstat(path); err == nil {
				brokenLink = path
			}
		}
	}
	if brokenLink != "" {
		return brokenLink
	}
	if len(candidates) == 0 {
		return ""
	}
	return candidates[0]
}

// expandPath resolves ~ and environment variables in a path the user typed.
// The default paths are real paths already, and a home folder can have a $ in
// its name.
func expandPath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err == nil {
			if p == "~" {
				return filepath.Clean(home)
			}
			return filepath.Join(home, p[2:])
		}
	}
	return os.ExpandEnv(p)
}

// sectionNames makes section names lower case, as the builders know them. An
// unknown name has no effect, like an unknown key, so only debugging shows it.
func sectionNames(names []string) []string {
	known := Default().Layout.Sections
	cleaned := make([]string, len(names))
	for i, name := range names {
		cleaned[i] = strings.ToLower(strings.TrimSpace(name))
		if !slices.Contains(known, cleaned[i]) && os.Getenv("SYSGREET_DEBUG") != "" {
			log.Printf("sysgreet config: unknown section %q", name)
		}
	}
	return cleaned
}

func mergeConfig(base *Config, override rawConfig) {
	mergeDisplay(base, override.Display)
	mergeASCII(base, override.ASCII)
	mergeLayout(base, override.Layout)
	mergeNetwork(base, override.Network)
	mergeMetadata(base, override.Version, override.CreatedAt)
}

func mergeDisplay(base *Config, display *rawDisplay) {
	if display == nil {
		return
	}
	if display.Hostname != nil {
		base.Display.Hostname = *display.Hostname
	}
	if display.OS != nil {
		base.Display.OS = *display.OS
	}
	if display.IPAddresses != nil {
		base.Display.IPAddresses = *display.IPAddresses
	}
	if display.RemoteIP != nil {
		base.Display.RemoteIP = *display.RemoteIP
	}
	if display.Uptime != nil {
		base.Display.Uptime = *display.Uptime
	}
	if display.User != nil {
		base.Display.User = *display.User
	}
	if display.Memory != nil {
		base.Display.Memory = *display.Memory
	}
	if display.Disk != nil {
		base.Display.Disk = *display.Disk
	}
	if display.Load != nil {
		base.Display.Load = *display.Load
	}
	if display.Datetime != nil {
		base.Display.Datetime = *display.Datetime
	}
	if display.LastLogin != nil {
		base.Display.LastLogin = *display.LastLogin
	}
}

func mergeASCII(base *Config, ascii *rawASCII) {
	if ascii == nil {
		return
	}
	if ascii.Font != nil && *ascii.Font != "" {
		base.ASCII.Font = *ascii.Font
	}
	if ascii.Color != nil && *ascii.Color != "" {
		setColor(&base.ASCII, *ascii.Color)
	}
	if ascii.Gradient != nil && len(*ascii.Gradient) > 0 {
		base.ASCII.Gradient = append([]string{}, (*ascii.Gradient)...)
	}
	if ascii.Monochrome != nil {
		base.ASCII.Monochrome = *ascii.Monochrome
	}
}

// setColor replaces the gradient that was in effect until now, because the renderer prefers a
// gradient over a single color. A gradient that is set next to the color is merged after it and wins.
func setColor(ascii *ASCIIConfig, color string) {
	ascii.Color = color
	ascii.Gradient = nil
}

func mergeLayout(base *Config, layout *rawLayout) {
	if layout == nil {
		return
	}
	if layout.Sections != nil && len(*layout.Sections) > 0 {
		base.Layout.Sections = append([]string{}, (*layout.Sections)...)
	}
	if layout.Compact != nil {
		base.Layout.Compact = *layout.Compact
	}
	if layout.MaxWidth != nil && *layout.MaxWidth >= 0 {
		base.Layout.MaxWidth = *layout.MaxWidth
	}
}

func mergeNetwork(base *Config, network *rawNetwork) {
	if network == nil {
		return
	}
	if network.ShowInterfaceNames != nil {
		base.Network.ShowInterfaceNames = *network.ShowInterfaceNames
	}
	if network.MaxInterfaces != nil {
		base.Network.MaxInterfaces = *network.MaxInterfaces
	}
}

func mergeMetadata(base *Config, version, createdAt *string) {
	if version != nil && *version != "" {
		base.Version = *version
	}
	if createdAt != nil && *createdAt != "" {
		base.CreatedAt = *createdAt
	}
}

func applyEnvOverrides(cfg *Config) {
	applyDisplayOverrides(&cfg.Display)
	applyASCIIOverrides(&cfg.ASCII)
	applyLayoutOverrides(&cfg.Layout)
	applyNetworkOverrides(&cfg.Network)
}

func applyDisplayOverrides(display *DisplayConfig) {
	boolFields := map[string]*bool{
		"SYSGREET_DISPLAY_HOSTNAME":     &display.Hostname,
		"SYSGREET_DISPLAY_OS":           &display.OS,
		"SYSGREET_DISPLAY_IP_ADDRESSES": &display.IPAddresses,
		"SYSGREET_DISPLAY_REMOTE_IP":    &display.RemoteIP,
		"SYSGREET_DISPLAY_UPTIME":       &display.Uptime,
		"SYSGREET_DISPLAY_USER":         &display.User,
		"SYSGREET_DISPLAY_MEMORY":       &display.Memory,
		"SYSGREET_DISPLAY_DISK":         &display.Disk,
		"SYSGREET_DISPLAY_LOAD":         &display.Load,
		"SYSGREET_DISPLAY_DATETIME":     &display.Datetime,
		"SYSGREET_DISPLAY_LAST_LOGIN":   &display.LastLogin,
	}
	for key, field := range boolFields {
		if v, ok := lookupBool(key); ok {
			*field = v
		}
	}
}

func applyASCIIOverrides(ascii *ASCIIConfig) {
	if font := os.Getenv("SYSGREET_ASCII_FONT"); font != "" {
		ascii.Font = font
	}
	if color := os.Getenv("SYSGREET_ASCII_COLOR"); color != "" {
		setColor(ascii, color)
	}
	if v, ok := lookupBool("SYSGREET_ASCII_MONOCHROME"); ok {
		ascii.Monochrome = v
	}
}

func applyLayoutOverrides(layout *LayoutConfig) {
	if v, ok := lookupBool("SYSGREET_LAYOUT_COMPACT"); ok {
		layout.Compact = v
	}
	if max := os.Getenv("SYSGREET_LAYOUT_MAX_WIDTH"); max != "" {
		if parsed, err := parseInt(max); err == nil && parsed >= 0 {
			layout.MaxWidth = parsed
		}
	}
	if sections := os.Getenv("SYSGREET_LAYOUT_SECTIONS"); sections != "" {
		parts := strings.Split(sections, ",")
		var cleaned []string
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed != "" {
				cleaned = append(cleaned, trimmed)
			}
		}
		if len(cleaned) > 0 {
			layout.Sections = cleaned
		}
	}
}

func applyNetworkOverrides(network *NetworkConfig) {
	if v, ok := lookupBool("SYSGREET_NETWORK_SHOW_INTERFACE_NAMES"); ok {
		network.ShowInterfaceNames = v
	}
	if max := os.Getenv("SYSGREET_NETWORK_MAX_INTERFACES"); max != "" {
		if parsed, err := parseInt(max); err == nil {
			network.MaxInterfaces = parsed
		}
	}
}

func lookupBool(key string) (bool, bool) {
	val, ok := os.LookupEnv(key)
	if !ok {
		return false, false
	}
	switch strings.ToLower(strings.TrimSpace(val)) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	default:
		// A typo such as "ture" must not silently flip the setting.
		return false, false
	}
}

func parseInt(input string) (int, error) {
	return strconv.Atoi(strings.TrimSpace(input))
}

type rawConfig struct {
	Display   *rawDisplay `yaml:"display" toml:"display"`
	ASCII     *rawASCII   `yaml:"ascii" toml:"ascii"`
	Layout    *rawLayout  `yaml:"layout" toml:"layout"`
	Network   *rawNetwork `yaml:"network" toml:"network"`
	Version   *string     `yaml:"version" toml:"version"`
	CreatedAt *string     `yaml:"created_at" toml:"created_at"`
}

type rawDisplay struct {
	Hostname    *bool `yaml:"hostname" toml:"hostname"`
	OS          *bool `yaml:"os" toml:"os"`
	IPAddresses *bool `yaml:"ip_addresses" toml:"ip_addresses"`
	RemoteIP    *bool `yaml:"remote_ip" toml:"remote_ip"`
	Uptime      *bool `yaml:"uptime" toml:"uptime"`
	User        *bool `yaml:"user" toml:"user"`
	Memory      *bool `yaml:"memory" toml:"memory"`
	Disk        *bool `yaml:"disk" toml:"disk"`
	Load        *bool `yaml:"load" toml:"load"`
	Datetime    *bool `yaml:"datetime" toml:"datetime"`
	LastLogin   *bool `yaml:"last_login" toml:"last_login"`
}

type rawASCII struct {
	Font       *string   `yaml:"font" toml:"font"`
	Color      *string   `yaml:"color" toml:"color"`
	Gradient   *[]string `yaml:"gradient,omitempty" toml:"gradient,omitempty"`
	Monochrome *bool     `yaml:"monochrome" toml:"monochrome"`
}

type rawLayout struct {
	Compact  *bool     `yaml:"compact" toml:"compact"`
	MaxWidth *int      `yaml:"max_width" toml:"max_width"`
	Sections *[]string `yaml:"sections" toml:"sections"`
}

type rawNetwork struct {
	ShowInterfaceNames *bool `yaml:"show_interface_names" toml:"show_interface_names"`
	MaxInterfaces      *int  `yaml:"max_interfaces" toml:"max_interfaces"`
}
