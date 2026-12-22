// Package benchmark provides configuration parsing, validation, and regression
// detection for the RTMX language scanner benchmark framework.
package benchmark

import (
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"
)

// ExemplarConfig describes the open source project used as a benchmark target.
type ExemplarConfig struct {
	Repo    string `yaml:"repo"`
	Ref     string `yaml:"ref"`
	License string `yaml:"license"`
}

// SyncConfig describes optional issue-backend sync validation.
type SyncConfig struct {
	Service       string            `yaml:"service"`
	Repo          string            `yaml:"repo"`
	Query         map[string]string `yaml:"query,omitempty"`
	ExpectedItems int               `yaml:"expected_items"`
}

// BenchmarkConfig describes a single language benchmark.
type BenchmarkConfig struct {
	Language          string         `yaml:"language"`
	Exemplar          ExemplarConfig `yaml:"exemplar"`
	CloneDepth        int            `yaml:"clone_depth"`
	SetupCommands     []string       `yaml:"setup_commands"`
	MarkerPatch       string         `yaml:"marker_patch"`
	ExpectedMarkers   int            `yaml:"expected_markers"`
	ScanCommand       string         `yaml:"scan_command"`
	VerifyCommand     string         `yaml:"verify_command"`
	TimeoutMinutes    int            `yaml:"timeout_minutes"`
	ExpectedBuildFile string         `yaml:"expected_build_file,omitempty"`
	Sync              *SyncConfig    `yaml:"sync,omitempty"`
}

// ParseConfig parses YAML data into a BenchmarkConfig.
func ParseConfig(data []byte) (*BenchmarkConfig, error) {
	var cfg BenchmarkConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parsing benchmark config: %w", err)
	}
	return &cfg, nil
}

// LoadConfig reads a YAML file and returns a validated BenchmarkConfig.
func LoadConfig(path string) (*BenchmarkConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading benchmark config %s: %w", path, err)
	}
	cfg, err := ParseConfig(data)
	if err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("validating benchmark config %s: %w", path, err)
	}
	return cfg, nil
}

// LookupFile returns the scalar at a dotted YAML key. Missing keys return "".
// REQ-BENCH-012: nested keys, including three levels, parse with yaml.v3.
func LookupFile(path, key string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading benchmark config %s: %w", path, err)
	}
	return Lookup(data, key)
}

// Lookup returns the scalar at a dotted YAML key using yaml.v3.
func Lookup(data []byte, key string) (string, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return "", fmt.Errorf("parsing benchmark config: %w", err)
	}
	node := &root
	if node.Kind == yaml.DocumentNode {
		if len(node.Content) == 0 {
			return "", nil
		}
		node = node.Content[0]
	}
	if key == "" {
		return "", fmt.Errorf("lookup key is empty")
	}
	for _, part := range strings.Split(key, ".") {
		if node.Kind != yaml.MappingNode {
			return "", nil
		}
		found := false
		for i := 0; i+1 < len(node.Content); i += 2 {
			if node.Content[i].Value == part {
				node = node.Content[i+1]
				found = true
				break
			}
		}
		if !found {
			return "", nil
		}
	}
	if node.Kind != yaml.ScalarNode {
		return "", nil
	}
	return node.Value, nil
}

// DumpConfig writes KEY=value lines for run-benchmark.sh.
// Parse uses yaml.v3; the shell script must not reparse YAML with grep/awk/sed.
func DumpConfig(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading benchmark config %s: %w", path, err)
	}
	cfg, err := ParseConfig(data)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	write := func(key, value string) error {
		if strings.ContainsAny(value, "\n\r") {
			return fmt.Errorf("benchmark config %s field %s contains a newline", path, key)
		}
		fmt.Fprintf(&b, "%s=%s\n", key, value)
		return nil
	}
	fields := [][2]string{
		{"language", cfg.Language},
		{"exemplar.repo", cfg.Exemplar.Repo},
		{"exemplar.ref", cfg.Exemplar.Ref},
		{"clone_depth", ""},
		{"marker_patch", cfg.MarkerPatch},
		{"expected_markers", ""},
		{"scan_command", cfg.ScanCommand},
		{"verify_command", cfg.VerifyCommand},
		{"timeout_minutes", ""},
	}
	if cfg.CloneDepth > 0 {
		fields[3][1] = fmt.Sprintf("%d", cfg.CloneDepth)
	}
	if cfg.ExpectedMarkers > 0 {
		fields[5][1] = fmt.Sprintf("%d", cfg.ExpectedMarkers)
	}
	if cfg.TimeoutMinutes > 0 {
		fields[8][1] = fmt.Sprintf("%d", cfg.TimeoutMinutes)
	}
	for _, field := range fields {
		if err := write(field[0], field[1]); err != nil {
			return "", err
		}
	}
	if err := write("setup_count", fmt.Sprintf("%d", len(cfg.SetupCommands))); err != nil {
		return "", err
	}
	for i, cmd := range cfg.SetupCommands {
		if err := write(fmt.Sprintf("setup_%d", i), cmd); err != nil {
			return "", err
		}
	}
	return b.String(), nil
}

// Validate checks that required fields are present and applies defaults.
func (c *BenchmarkConfig) Validate() error {
	if c.Language == "" {
		return fmt.Errorf("language is required")
	}
	if c.Exemplar.Repo == "" {
		return fmt.Errorf("exemplar.repo is required")
	}
	if c.Exemplar.Ref == "" {
		return fmt.Errorf("exemplar.ref is required")
	}
	if c.ExpectedMarkers <= 0 {
		return fmt.Errorf("expected_markers must be positive")
	}
	if c.ScanCommand == "" {
		return fmt.Errorf("scan_command is required")
	}
	if c.CloneDepth <= 0 {
		c.CloneDepth = 1
	}
	if c.TimeoutMinutes <= 0 {
		c.TimeoutMinutes = 10
	}
	return nil
}
