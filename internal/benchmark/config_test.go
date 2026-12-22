package benchmark

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestParseBenchmarkConfig(t *testing.T) {
	tests := []struct {
		name           string
		yaml           string
		wantLanguage   string
		wantRepo       string
		wantRef        string
		wantLicense    string
		wantDepth      int
		wantPatch      string
		wantMarkers    int
		wantScan       string
		wantVerify     string
		wantTimeout    int
		wantSetupCount int
	}{
		{
			name: "full config",
			yaml: `
language: go
exemplar:
  repo: cli/cli
  ref: v2.60.0
  license: MIT
clone_depth: 1
setup_commands:
  - go mod download
marker_patch: patches/go/cli-cli.patch
expected_markers: 25
scan_command: rtmx from-tests --format json .
verify_command: go test -json ./...
timeout_minutes: 10
`,
			wantLanguage:   "go",
			wantRepo:       "cli/cli",
			wantRef:        "v2.60.0",
			wantLicense:    "MIT",
			wantDepth:      1,
			wantPatch:      "patches/go/cli-cli.patch",
			wantMarkers:    25,
			wantScan:       "rtmx from-tests --format json .",
			wantVerify:     "go test -json ./...",
			wantTimeout:    10,
			wantSetupCount: 1,
		},
		{
			name: "minimal config with defaults",
			yaml: `
language: python
exemplar:
  repo: psf/requests
  ref: v2.32.0
expected_markers: 20
scan_command: rtmx from-tests --format json .
`,
			wantLanguage: "python",
			wantRepo:     "psf/requests",
			wantRef:      "v2.32.0",
			wantMarkers:  20,
			wantScan:     "rtmx from-tests --format json .",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := ParseConfig([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("ParseConfig() error = %v", err)
			}
			if cfg.Language != tt.wantLanguage {
				t.Errorf("Language = %q, want %q", cfg.Language, tt.wantLanguage)
			}
			if cfg.Exemplar.Repo != tt.wantRepo {
				t.Errorf("Exemplar.Repo = %q, want %q", cfg.Exemplar.Repo, tt.wantRepo)
			}
			if cfg.Exemplar.Ref != tt.wantRef {
				t.Errorf("Exemplar.Ref = %q, want %q", cfg.Exemplar.Ref, tt.wantRef)
			}
			if tt.wantLicense != "" && cfg.Exemplar.License != tt.wantLicense {
				t.Errorf("Exemplar.License = %q, want %q", cfg.Exemplar.License, tt.wantLicense)
			}
			if tt.wantDepth != 0 && cfg.CloneDepth != tt.wantDepth {
				t.Errorf("CloneDepth = %d, want %d", cfg.CloneDepth, tt.wantDepth)
			}
			if tt.wantPatch != "" && cfg.MarkerPatch != tt.wantPatch {
				t.Errorf("MarkerPatch = %q, want %q", cfg.MarkerPatch, tt.wantPatch)
			}
			if cfg.ExpectedMarkers != tt.wantMarkers {
				t.Errorf("ExpectedMarkers = %d, want %d", cfg.ExpectedMarkers, tt.wantMarkers)
			}
			if cfg.ScanCommand != tt.wantScan {
				t.Errorf("ScanCommand = %q, want %q", cfg.ScanCommand, tt.wantScan)
			}
			if tt.wantVerify != "" && cfg.VerifyCommand != tt.wantVerify {
				t.Errorf("VerifyCommand = %q, want %q", cfg.VerifyCommand, tt.wantVerify)
			}
			if tt.wantTimeout != 0 && cfg.TimeoutMinutes != tt.wantTimeout {
				t.Errorf("TimeoutMinutes = %d, want %d", cfg.TimeoutMinutes, tt.wantTimeout)
			}
			if tt.wantSetupCount != 0 && len(cfg.SetupCommands) != tt.wantSetupCount {
				t.Errorf("SetupCommands count = %d, want %d", len(cfg.SetupCommands), tt.wantSetupCount)
			}
		})
	}
}

func TestValidateBenchmarkConfig(t *testing.T) {
	tests := []struct {
		name    string
		config  BenchmarkConfig
		wantErr string
	}{
		{
			name:    "missing language",
			config:  BenchmarkConfig{Exemplar: ExemplarConfig{Repo: "a/b", Ref: "v1"}, ExpectedMarkers: 1, ScanCommand: "scan"},
			wantErr: "language is required",
		},
		{
			name:    "missing repo",
			config:  BenchmarkConfig{Language: "go", Exemplar: ExemplarConfig{Ref: "v1"}, ExpectedMarkers: 1, ScanCommand: "scan"},
			wantErr: "exemplar.repo is required",
		},
		{
			name:    "missing ref",
			config:  BenchmarkConfig{Language: "go", Exemplar: ExemplarConfig{Repo: "a/b"}, ExpectedMarkers: 1, ScanCommand: "scan"},
			wantErr: "exemplar.ref is required",
		},
		{
			name:    "zero expected markers",
			config:  BenchmarkConfig{Language: "go", Exemplar: ExemplarConfig{Repo: "a/b", Ref: "v1"}, ExpectedMarkers: 0, ScanCommand: "scan"},
			wantErr: "expected_markers must be positive",
		},
		{
			name:    "missing scan command",
			config:  BenchmarkConfig{Language: "go", Exemplar: ExemplarConfig{Repo: "a/b", Ref: "v1"}, ExpectedMarkers: 1},
			wantErr: "scan_command is required",
		},
		{
			name:   "defaults applied for clone_depth",
			config: BenchmarkConfig{Language: "go", Exemplar: ExemplarConfig{Repo: "a/b", Ref: "v1"}, ExpectedMarkers: 1, ScanCommand: "scan"},
		},
		{
			name:   "defaults applied for timeout",
			config: BenchmarkConfig{Language: "go", Exemplar: ExemplarConfig{Repo: "a/b", Ref: "v1"}, ExpectedMarkers: 1, ScanCommand: "scan"},
		},
		{
			name:   "valid full config",
			config: BenchmarkConfig{Language: "go", Exemplar: ExemplarConfig{Repo: "a/b", Ref: "v1"}, ExpectedMarkers: 25, ScanCommand: "scan", CloneDepth: 1, TimeoutMinutes: 10},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.config.Validate()
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("Validate() expected error containing %q", tt.wantErr)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("Validate() error = %q, want containing %q", err.Error(), tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}
			if tt.config.CloneDepth <= 0 {
				t.Error("CloneDepth should have been defaulted")
			}
			if tt.config.TimeoutMinutes <= 0 {
				t.Error("TimeoutMinutes should have been defaulted")
			}
		})
	}
}

// TestLoadAllBenchmarkConfigs validates every real config in benchmarks/configs/*.yaml.
// This is the REQ-BENCH-014 acceptance test: it runs on every PR and catches
// malformed or incomplete configs before they reach the nightly benchmark workflow.
func TestLoadAllBenchmarkConfigs(t *testing.T) {
	// Find repo root by walking up from the test file location.
	// internal/benchmark/ is two levels below the repo root.
	repoRoot := filepath.Join("..", "..")
	configDir := filepath.Join(repoRoot, "benchmarks", "configs")

	entries, err := os.ReadDir(configDir)
	if err != nil {
		t.Fatalf("reading config dir %s: %v", configDir, err)
	}

	var yamlFiles []string
	for _, e := range entries {
		if !e.IsDir() && filepath.Ext(e.Name()) == ".yaml" {
			yamlFiles = append(yamlFiles, filepath.Join(configDir, e.Name()))
		}
	}

	if len(yamlFiles) == 0 {
		t.Fatal("no .yaml config files found in benchmarks/configs/")
	}

	for _, path := range yamlFiles {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			cfg, err := LoadConfig(path)
			if err != nil {
				t.Fatalf("LoadConfig(%s): %v", name, err)
			}
			// Verify critical fields that the shell script depends on
			if cfg.Language == "" {
				t.Error("language is empty")
			}
			if cfg.Exemplar.Repo == "" {
				t.Error("exemplar.repo is empty")
			}
			if cfg.Exemplar.Ref == "" {
				t.Error("exemplar.ref is empty")
			}
			if cfg.ExpectedMarkers <= 0 {
				t.Error("expected_markers must be positive")
			}
			if cfg.ScanCommand == "" {
				t.Error("scan_command is empty")
			}
		})
	}
}

// TestShellParserNestedFields verifies that run-benchmark.sh extracts nested
// exemplar fields through the real YAML parser, not a reimplemented awk range.
// Regression for the 2026-04-11..16 outage where nested extraction returned empty.
func TestShellParserNestedFields(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell parser test requires bash")
	}
	repoRoot := filepath.Join("..", "..")
	scriptPath := filepath.Join(repoRoot, "benchmarks", "scripts", "run-benchmark.sh")
	configPath := filepath.Join(repoRoot, "benchmarks", "configs", "python.yaml")

	out, err := runBenchmarkDryRun(t, scriptPath, configPath)
	if err != nil {
		t.Fatalf("run-benchmark.sh --dry-run failed: %v\n%s", err, out)
	}
	if !strings.Contains(out, "exemplar.repo:") || !strings.Contains(out, "psf/requests") {
		t.Fatalf("dry-run did not print exemplar.repo psf/requests:\n%s", out)
	}
	if !strings.Contains(out, "exemplar.ref:") || !strings.Contains(out, "v2.32.3") {
		t.Fatalf("dry-run did not print exemplar.ref v2.32.3:\n%s", out)
	}
}

func absPath(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func runBenchmarkDryRun(t *testing.T, scriptPath, configPath string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", absPath(t, scriptPath), absPath(t, configPath), t.TempDir(), "--dry-run")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func runBenchmarkGet(t *testing.T, scriptPath, configPath, key string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", absPath(t, scriptPath), "--get", key, absPath(t, configPath))
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestSyncConfig validates SyncConfig parsing from YAML.
// REQ-BENCH-008: Issue-backend sync validation in benchmarks.
func TestSyncConfig(t *testing.T) {
	t.Run("parses_sync_section", func(t *testing.T) {
		yamlData := []byte(`
language: go
exemplar:
  repo: cli/cli
  ref: v2.60.0
expected_markers: 25
scan_command: rtmx from-tests --format json .
sync:
  service: github
  repo: cli/cli
  query:
    labels: enhancement
    state: open
  expected_items: 50
`)
		cfg, err := ParseConfig(yamlData)
		if err != nil {
			t.Fatalf("ParseConfig failed: %v", err)
		}
		if cfg.Sync == nil {
			t.Fatal("Sync config should not be nil")
		}
		if cfg.Sync.Service != "github" {
			t.Errorf("Sync.Service = %q, want %q", cfg.Sync.Service, "github")
		}
		if cfg.Sync.Repo != "cli/cli" {
			t.Errorf("Sync.Repo = %q, want %q", cfg.Sync.Repo, "cli/cli")
		}
		if cfg.Sync.ExpectedItems != 50 {
			t.Errorf("Sync.ExpectedItems = %d, want %d", cfg.Sync.ExpectedItems, 50)
		}
		if cfg.Sync.Query["labels"] != "enhancement" {
			t.Errorf("Sync.Query[labels] = %q, want %q", cfg.Sync.Query["labels"], "enhancement")
		}
	})

	t.Run("nil_when_absent", func(t *testing.T) {
		yamlData := []byte(`
language: go
exemplar:
  repo: cli/cli
  ref: v2.60.0
expected_markers: 25
scan_command: rtmx from-tests --format json .
`)
		cfg, err := ParseConfig(yamlData)
		if err != nil {
			t.Fatalf("ParseConfig failed: %v", err)
		}
		if cfg.Sync != nil {
			t.Error("Sync config should be nil when not specified")
		}
	})
}

// TestYAMLParserRealParser validates that config parsing uses Go yaml.v3
// (a real YAML parser) not grep/awk/sed, and handles deep nesting correctly.
// REQ-BENCH-012: Real YAML parser for benchmark configs.
func TestYAMLParserRealParser(t *testing.T) {
	t.Run("nested_three_levels_deep", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("shell parser test requires bash")
		}
		// yaml.v3 handles arbitrary nesting; grep/awk fails here
		dir := t.TempDir()
		configPath := filepath.Join(dir, "nested.yaml")
		yamlData := []byte(`
language: go
exemplar:
  repo: cli/cli
  ref: v2.60.0
  nested:
    deep_key: deep_value
expected_markers: 25
scan_command: rtmx from-tests --format json .
`)
		if err := os.WriteFile(configPath, yamlData, 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := ParseConfig(yamlData)
		if err != nil {
			t.Fatalf("ParseConfig with deep nesting failed: %v", err)
		}
		if cfg.Language != "go" {
			t.Errorf("Language = %q, want %q", cfg.Language, "go")
		}
		if cfg.Exemplar.Repo != "cli/cli" {
			t.Errorf("Exemplar.Repo = %q, want %q", cfg.Exemplar.Repo, "cli/cli")
		}

		got, err := LookupFile(configPath, "exemplar.nested.deep_key")
		if err != nil {
			t.Fatalf("LookupFile three-level key: %v", err)
		}
		if got != "deep_value" {
			t.Errorf("LookupFile = %q, want %q", got, "deep_value")
		}

		repoRoot := filepath.Join("..", "..")
		scriptPath := filepath.Join(repoRoot, "benchmarks", "scripts", "run-benchmark.sh")
		out, err := runBenchmarkGet(t, scriptPath, configPath, "exemplar.nested.deep_key")
		if err != nil {
			t.Fatalf("run-benchmark.sh --get failed: %v\n%s", err, out)
		}
		if strings.TrimSpace(out) != "deep_value" {
			t.Errorf("script --get = %q, want %q", strings.TrimSpace(out), "deep_value")
		}

		dry, err := runBenchmarkDryRun(t, scriptPath, configPath)
		if err != nil {
			t.Fatalf("dry-run of three-level config failed: %v\n%s", err, dry)
		}
		if !strings.Contains(dry, "cli/cli") || !strings.Contains(dry, "v2.60.0") {
			t.Errorf("dry-run lost nested exemplar fields:\n%s", dry)
		}
	})

	t.Run("all_configs_parse_with_go_yaml_v3", func(t *testing.T) {
		repoRoot := filepath.Join("..", "..")
		configDir := filepath.Join(repoRoot, "benchmarks", "configs")
		entries, err := os.ReadDir(configDir)
		if err != nil {
			t.Fatalf("reading config dir: %v", err)
		}

		parsed := 0
		for _, e := range entries {
			if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
				continue
			}
			path := filepath.Join(configDir, e.Name())
			cfg, err := LoadConfig(path)
			if err != nil {
				t.Errorf("%s: LoadConfig failed: %v", e.Name(), err)
				continue
			}
			// Verify nested exemplar fields parsed correctly (not empty)
			if cfg.Exemplar.Repo == "" {
				t.Errorf("%s: exemplar.repo is empty after Go yaml.v3 parse", e.Name())
			}
			if cfg.Exemplar.Ref == "" {
				t.Errorf("%s: exemplar.ref is empty after Go yaml.v3 parse", e.Name())
			}
			parsed++
		}
		if parsed != 23 {
			t.Errorf("expected 23 configs, parsed %d", parsed)
		}

		if runtime.GOOS == "windows" {
			return
		}
		scriptPath := filepath.Join(repoRoot, "benchmarks", "scripts", "run-benchmark.sh")
		script, readErr := os.ReadFile(scriptPath)
		if readErr != nil {
			t.Fatal(readErr)
		}
		src := string(script)
		if strings.Contains(src, "get_field()") || strings.Contains(src, "get_nested_field()") {
			t.Error("run-benchmark.sh still parses config with grep/awk/sed helpers")
		}
		if strings.Contains(src, "grep/sed") {
			t.Error("run-benchmark.sh still documents grep/sed config parsing")
		}

		for _, e := range entries {
			if e.IsDir() || filepath.Ext(e.Name()) != ".yaml" {
				continue
			}
			path := filepath.Join(configDir, e.Name())
			cfg, err := LoadConfig(path)
			if err != nil {
				t.Errorf("%s: LoadConfig failed: %v", e.Name(), err)
				continue
			}
			out, err := runBenchmarkDryRun(t, scriptPath, path)
			if err != nil {
				t.Errorf("%s: dry-run failed: %v\n%s", e.Name(), err, out)
				continue
			}
			if !strings.Contains(out, cfg.Language) {
				t.Errorf("%s: dry-run language mismatch, want %q\n%s", e.Name(), cfg.Language, out)
			}
			if !strings.Contains(out, cfg.Exemplar.Repo) {
				t.Errorf("%s: dry-run repo mismatch, want %q\n%s", e.Name(), cfg.Exemplar.Repo, out)
			}
			if !strings.Contains(out, cfg.Exemplar.Ref) {
				t.Errorf("%s: dry-run ref mismatch, want %q\n%s", e.Name(), cfg.Exemplar.Ref, out)
			}
			if !strings.Contains(out, fmt.Sprintf("%d", cfg.ExpectedMarkers)) {
				t.Errorf("%s: dry-run expected_markers mismatch, want %d\n%s", e.Name(), cfg.ExpectedMarkers, out)
			}
		}
	})

	t.Run("shell_compatible_get_field_output", func(t *testing.T) {
		// Verify that Go parser matches what the shell script's get_field would return
		// for top-level fields (no nesting) -- a basic parity sanity check.
		yamlData := []byte(`
language: python
exemplar:
  repo: psf/requests
  ref: v2.31.0
expected_markers: 20
scan_command: rtmx from-tests --format json .
`)
		cfg, err := ParseConfig(yamlData)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Language != "python" {
			t.Errorf("Language = %q, want %q", cfg.Language, "python")
		}
		if cfg.ExpectedMarkers != 20 {
			t.Errorf("ExpectedMarkers = %d, want %d", cfg.ExpectedMarkers, 20)
		}
		if cfg.Exemplar.Repo != "psf/requests" {
			t.Errorf("Exemplar.Repo = %q, want %q", cfg.Exemplar.Repo, "psf/requests")
		}
	})
}

func TestLoadConfigFromFile(t *testing.T) {
	t.Run("valid file", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "go.yaml")
		data := []byte(`
language: go
exemplar:
  repo: cli/cli
  ref: v2.60.0
expected_markers: 25
scan_command: rtmx from-tests --format json .
`)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := LoadConfig(path)
		if err != nil {
			t.Fatalf("LoadConfig() error = %v", err)
		}
		if cfg.Language != "go" {
			t.Errorf("Language = %q, want %q", cfg.Language, "go")
		}
	})

	t.Run("missing file", func(t *testing.T) {
		_, err := LoadConfig("/nonexistent/path.yaml")
		if err == nil {
			t.Fatal("LoadConfig() expected error for missing file")
		}
	})

	t.Run("invalid yaml", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "bad.yaml")
		if err := os.WriteFile(path, []byte("{{invalid"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadConfig(path)
		if err == nil {
			t.Fatal("LoadConfig() expected error for invalid YAML")
		}
	})
}
