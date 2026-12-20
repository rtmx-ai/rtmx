// Package config provides configuration management for RTMX.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// Config represents the RTMX configuration.
type Config struct {
	RTMX RTMXConfig `yaml:"rtmx"`
}

// RTMXConfig contains the main RTMX settings.
type RTMXConfig struct {
	// Database is the path to the RTM database CSV file.
	Database string `yaml:"database"`

	// RequirementsDir is the directory containing requirement spec files.
	RequirementsDir string `yaml:"requirements_dir"`

	// Schema is the schema name (core or custom).
	Schema string `yaml:"schema"`

	// ReqIDPattern optionally overrides the regular expression used to
	// validate requirement IDs. When empty, the built-in default is used
	// (REQ-<CATEGORY>-<NUMBER> with a single- or multi-segment uppercase
	// alphanumeric category, e.g. REQ-SW-009 or REQ-INFRA-DT-002). Projects
	// with a different identifier convention can set their own anchored regex.
	ReqIDPattern string `yaml:"req_id_pattern,omitempty"`

	// Pytest configuration
	Pytest PytestConfig `yaml:"pytest"`

	// Phases maps phase numbers to descriptions.
	Phases map[int]string `yaml:"phases"`

	// Agents configuration for AI assistants.
	Agents AgentsConfig `yaml:"agents"`

	// Adapters configuration for external integrations.
	Adapters AdaptersConfig `yaml:"adapters"`

	// MCP configuration for Model Context Protocol.
	MCP MCPConfig `yaml:"mcp"`

	// Verify configuration for closed-loop verification.
	Verify VerifyConfig `yaml:"verify"`

	// Completeness configuration for multi-dimensional COMPLETE determination.
	Completeness CompletenessConfig `yaml:"completeness"`

	// ReqIFStableAttribute is the ReqIF attribute LONG-NAME used as
	// alm_object_id when FOREIGN-ID is absent. Empty skips this fallback.
	ReqIFStableAttribute string `yaml:"reqif_stable_attribute,omitempty"`

	// Sync configuration for collaboration.
	Sync SyncConfig `yaml:"sync"`

	// Auth configuration for authentication.
	Auth AuthConfig `yaml:"auth"`

	// Ziti configuration for zero-trust networking.
	Ziti ZitiConfig `yaml:"ziti"`

	// Integrity configuration for proof-of-verification enforcement.
	Integrity IntegrityConfig `yaml:"integrity"`

	// VersionPolicy configuration for category-driven version increment rules.
	VersionPolicy VersionPolicyConfig `yaml:"version_policy"`

	// Workspace lists member projects whose roots also resolve test references
	// (REQ-MONO-072a).
	Workspace WorkspaceConfig `yaml:"workspace"`
}

// WorkspaceConfig is the monorepo/workspace project registry.
type WorkspaceConfig struct {
	Projects []WorkspaceProject `yaml:"projects"`
}

// WorkspaceProject is one member of a workspace.
type WorkspaceProject struct {
	Name string `yaml:"name"`
	Path string `yaml:"path"`
}

// VerifyConfig contains verification settings.
type VerifyConfig struct {
	AutoUpdate bool            `yaml:"auto_update"`
	Thresholds ThresholdConfig `yaml:"thresholds"`
	AuditLog   bool            `yaml:"audit_log"`
	WarnStale  *bool           `yaml:"warn_stale,omitempty"`
	AutoVerify bool            `yaml:"auto_verify"`
	// Attestation selects how COMPLETE rows without a verifier attestation are
	// treated: "advisory" (default; report) or "required" (count as PARTIAL).
	Attestation string `yaml:"attestation,omitempty"`
	// Airgap forces verify to use only the local broker and never dial outbound
	// network for attestation (REQ-MONO-069i). Also enabled by RTMX_AIRGAP=1.
	Airgap bool `yaml:"airgap,omitempty"`
	// AcceptedTiers optionally narrows the administrator's accepted_tiers policy
	// (e.g. requiring ["ci"] only). It can never loosen past machine/org policy
	// (REQ-MONO-077e).
	AcceptedTiers []string `yaml:"accepted_tiers,omitempty"`
}

// ShouldWarnStale returns true if staleness warnings are enabled (default: true).
func (v VerifyConfig) ShouldWarnStale() bool {
	if v.WarnStale == nil {
		return true
	}
	return *v.WarnStale
}

// ThresholdConfig defines warn and fail thresholds for status changes.
type ThresholdConfig struct {
	Warn int `yaml:"warn"`
	Fail int `yaml:"fail"`
}

// CompletenessConfig controls how COMPLETE status is determined from test
// evidence in the cross-language results path (rtmx verify --results).
//
// Policy "simple" (default) preserves the historical rule: a requirement is
// COMPLETE when it has at least one passing test and no failing tests.
//
// Policy "combinations" requires evidence across multiple test dimensions: a
// requirement is COMPLETE only when its passing tests cover at least
// MinCombinations distinct tuples of the configured Dimensions (a subset of
// scope, technique, env). This lets systems-engineering projects declare a
// multi-dimensional definition of "done" while simpler projects keep the
// one-dimensional default. The policy applies only where dimension markers are
// available (the results path); the native go-test path always uses "simple".
type CompletenessConfig struct {
	// Policy is "simple" (default) or "combinations".
	Policy string `yaml:"policy"`

	// Dimensions are the marker dimensions forming the completeness tuple.
	// Valid values: "scope", "technique", "env". Used only for "combinations".
	Dimensions []string `yaml:"dimensions"`

	// MinCombinations is the minimum number of distinct dimension tuples that
	// passing tests must cover for COMPLETE. Defaults to 1 when unset.
	MinCombinations int `yaml:"min_combinations"`

	// RequireAllPass, when true (default), downgrades a COMPLETE requirement to
	// PARTIAL if any of its tests fail, regardless of policy.
	RequireAllPass *bool `yaml:"require_all_pass,omitempty"`

	// Vocabulary optionally extends the accepted marker-dimension values
	// (scope, technique, env) for results validation. See REQ-VERIFY-010.
	Vocabulary VocabularyConfig `yaml:"vocabulary,omitempty"`
}

// VocabularyConfig extends the accepted marker-dimension values for results
// validation. Values in each field are accepted in addition to the built-in
// vocabulary; an empty field uses only the built-ins.
type VocabularyConfig struct {
	Scopes     []string `yaml:"scopes,omitempty"`
	Techniques []string `yaml:"techniques,omitempty"`
	Envs       []string `yaml:"envs,omitempty"`
}

// IsCombinations reports whether the multi-dimensional policy is active.
func (c CompletenessConfig) IsCombinations() bool {
	return c.Policy == "combinations"
}

// ShouldRequireAllPass reports whether any failing test downgrades COMPLETE to
// PARTIAL. Defaults to true when unset.
func (c CompletenessConfig) ShouldRequireAllPass() bool {
	if c.RequireAllPass == nil {
		return true
	}
	return *c.RequireAllPass
}

// EffectiveMinCombinations returns the minimum tuple count, defaulting to 1.
func (c CompletenessConfig) EffectiveMinCombinations() int {
	if c.MinCombinations < 1 {
		return 1
	}
	return c.MinCombinations
}

// PytestConfig contains pytest-related settings.
type PytestConfig struct {
	MarkerPrefix    string `yaml:"marker_prefix"`
	RegisterMarkers bool   `yaml:"register_markers"`
}

// AgentsConfig contains AI agent settings.
type AgentsConfig struct {
	Claude      AgentConfig `yaml:"claude"`
	Cursor      AgentConfig `yaml:"cursor"`
	Copilot     AgentConfig `yaml:"copilot"`
	TemplateDir string      `yaml:"template_dir"`
}

// AgentConfig represents configuration for a single AI agent.
type AgentConfig struct {
	Enabled    bool   `yaml:"enabled"`
	ConfigPath string `yaml:"config_path"`
}

// AdaptersConfig contains external integration settings.
type AdaptersConfig struct {
	GitHub  GitHubConfig  `yaml:"github"`
	Jira    JiraConfig    `yaml:"jira"`
	Asana   AsanaConfig   `yaml:"asana"`
	Monday  MondayConfig  `yaml:"monday"`
	GitLab  GitLabConfig  `yaml:"gitlab"`
	Slack   SlackConfig   `yaml:"slack"`
	Webhook WebhookConfig `yaml:"webhook"`
}

// GitHubConfig contains GitHub integration settings.
type GitHubConfig struct {
	Enabled       bool              `yaml:"enabled"`
	Repo          string            `yaml:"repo"`
	TokenEnv      string            `yaml:"token_env"`
	Labels        GitHubLabels      `yaml:"labels"`
	StatusMapping map[string]string `yaml:"status_mapping"`
}

// GitHubLabels contains GitHub label configuration.
type GitHubLabels struct {
	Requirement string `yaml:"requirement"`
}

// GitHubAdapterConfig is an alias for GitHubConfig used by the adapter.
type GitHubAdapterConfig = GitHubConfig

// JiraConfig contains Jira integration settings.
type JiraConfig struct {
	Enabled       bool              `yaml:"enabled"`
	Server        string            `yaml:"server"`
	Project       string            `yaml:"project"`
	TokenEnv      string            `yaml:"token_env"`
	EmailEnv      string            `yaml:"email_env"`
	IssueType     string            `yaml:"issue_type"`
	JQLFilter     string            `yaml:"jql_filter"`
	Labels        []string          `yaml:"labels"`
	StatusMapping map[string]string `yaml:"status_mapping"`
}

// JiraAdapterConfig is an alias for JiraConfig used by the adapter.
type JiraAdapterConfig = JiraConfig

// AsanaConfig contains Asana integration settings.
type AsanaConfig struct {
	Enabled       bool              `yaml:"enabled"`
	WorkspaceGID  string            `yaml:"workspace_gid"`
	ProjectGID    string            `yaml:"project_gid"`
	TokenEnv      string            `yaml:"token_env"`
	StatusMapping map[string]string `yaml:"status_mapping"`
}

// AsanaAdapterConfig is an alias for AsanaConfig used by the adapter.
type AsanaAdapterConfig = AsanaConfig

// MondayConfig contains Monday.com integration settings.
type MondayConfig struct {
	Enabled       bool              `yaml:"enabled"`
	BoardID       string            `yaml:"board_id"`
	TokenEnv      string            `yaml:"token_env"`
	StatusMapping map[string]string `yaml:"status_mapping"`
}

// MondayAdapterConfig is an alias for MondayConfig used by the adapter.
type MondayAdapterConfig = MondayConfig

// GitLabConfig contains GitLab integration settings.
type GitLabConfig struct {
	Enabled       bool              `yaml:"enabled"`
	Server        string            `yaml:"server"`
	Project       string            `yaml:"project"`
	TokenEnv      string            `yaml:"token_env"`
	StatusMapping map[string]string `yaml:"status_mapping"`
}

// GitLabAdapterConfig is an alias for GitLabConfig used by the adapter.
type GitLabAdapterConfig = GitLabConfig

// SlackConfig contains Slack integration settings.
type SlackConfig struct {
	Enabled    bool              `yaml:"enabled"`
	TokenEnv   string            `yaml:"token_env"`
	SigningEnv string            `yaml:"signing_secret_env"`
	Channels   map[string]string `yaml:"channels"`
}

// SlackAdapterConfig is an alias for SlackConfig used by the adapter.
type SlackAdapterConfig = SlackConfig

// WebhookConfig contains outbound webhook settings.
type WebhookConfig struct {
	Enabled    bool     `yaml:"enabled"`
	URL        string   `yaml:"url"`
	SecretEnv  string   `yaml:"secret_env"`
	Events     []string `yaml:"events"`
	MaxRetries int      `yaml:"max_retries"`
}

// WebhookAdapterConfig is an alias for WebhookConfig used by the adapter.
type WebhookAdapterConfig = WebhookConfig

// MCPConfig contains Model Context Protocol settings.
type MCPConfig struct {
	Enabled bool   `yaml:"enabled"`
	Port    int    `yaml:"port"`
	Host    string `yaml:"host"`
}

// SyncConfig contains collaboration settings.
type SyncConfig struct {
	ConflictResolution string                `yaml:"conflict_resolution"`
	Remotes            map[string]SyncRemote `yaml:"remotes"`
	Grants             []SyncGrant           `yaml:"grants,omitempty"`
	Adjudication       AdjudicationConfig    `yaml:"adjudication,omitempty"`
	// URL is the project Sync room endpoint. A non-empty URL or Room marks
	// the project Sync-connected so Git CSV merge must refuse (REQ-MONO-079a).
	URL string `yaml:"url,omitempty"`
	// Room is the project Sync room name when the project is Sync-connected.
	Room string `yaml:"room,omitempty"`
}

// AdjudicationConfig contains automated requirement PR adjudication settings.
type AdjudicationConfig struct {
	Enabled   bool                     `yaml:"enabled"`
	Rules     []AdjudicationRuleConfig `yaml:"rules,omitempty"`
	AutoMerge AdjudicationAutoMerge    `yaml:"auto_merge,omitempty"`
	Labels    AdjudicationLabels       `yaml:"labels,omitempty"`
}

// AdjudicationRuleConfig defines a single adjudication rule in configuration.
type AdjudicationRuleConfig struct {
	Name              string `yaml:"name"`
	Category          string `yaml:"category,omitempty"`
	PriorityThreshold string `yaml:"priority_threshold,omitempty"`
	Phase             int    `yaml:"phase,omitempty"`
	Action            string `yaml:"action"`
}

// AdjudicationAutoMerge controls automatic merge behavior.
type AdjudicationAutoMerge struct {
	Enabled    bool     `yaml:"enabled"`
	Conditions []string `yaml:"conditions,omitempty"`
}

// AdjudicationLabels defines PR labels for adjudication outcomes.
type AdjudicationLabels struct {
	Pass string `yaml:"pass"`
	Fail string `yaml:"fail"`
	Auto string `yaml:"auto"`
}

// SyncGrant represents an access delegation to a remote collaborator.
type SyncGrant struct {
	ID          string          `yaml:"id"`
	Grantee     string          `yaml:"grantee"`
	Role        string          `yaml:"role"`
	Constraints GrantConstraint `yaml:"constraints,omitempty"`
	CreatedAt   string          `yaml:"created_at"`
	CreatedBy   string          `yaml:"created_by"`
}

// GrantConstraint limits which requirements are visible to a grantee.
type GrantConstraint struct {
	Categories        []string `yaml:"categories,omitempty"`
	RequirementIDs    []string `yaml:"requirement_ids,omitempty"`
	ExcludeCategories []string `yaml:"exclude_categories,omitempty"`
	ExpiresAt         string   `yaml:"expires_at,omitempty"`
}

// SyncRemote represents a remote RTM repository.
type SyncRemote struct {
	Repo     string `yaml:"repo"`
	Database string `yaml:"database"`
	Path     string `yaml:"path"`
}

// AuthConfig contains authentication settings.
type AuthConfig struct {
	Provider     string   `yaml:"provider"`
	Issuer       string   `yaml:"issuer"`
	ClientID     string   `yaml:"client_id"`
	Scopes       []string `yaml:"scopes"`
	CallbackPort int      `yaml:"callback_port"`
}

// ZitiConfig contains OpenZiti zero-trust networking settings.
type ZitiConfig struct {
	Controller  string            `yaml:"controller"`
	IdentityDir string            `yaml:"identity_dir"`
	Services    map[string]string `yaml:"services"`
}

// VersionPolicyConfig maps requirement categories to semver increment levels.
type VersionPolicyConfig struct {
	// Categories maps category names to increment levels (major, minor, patch, none).
	Categories map[string]string `yaml:"categories"`

	// Subcategories maps "Category/Subcategory" to increment levels for finer control.
	Subcategories map[string]string `yaml:"subcategories"`

	// Default is the increment level for unmapped categories (default: "patch").
	Default string `yaml:"default"`

	// Enforcement controls policy check behavior: "off", "warn", "enforce".
	Enforcement string `yaml:"enforcement"`

	// BackwardCompatible when true fails the gate on major-level requirements
	// unless the version tag is itself a major bump.
	BackwardCompatible *bool `yaml:"backward_compatible,omitempty"`
}

// IncrementLevel returns the semver increment level for a category/subcategory pair.
// Subcategory overrides take precedence over category-level mappings.
func (v *VersionPolicyConfig) IncrementLevel(category, subcategory string) string {
	if v == nil {
		return "patch"
	}
	// Subcategory override (more specific)
	if subcategory != "" && v.Subcategories != nil {
		key := category + "/" + subcategory
		if level, ok := v.Subcategories[key]; ok {
			return level
		}
	}
	// Category level
	if v.Categories != nil {
		if level, ok := v.Categories[category]; ok {
			return level
		}
	}
	// Default
	if v.Default != "" {
		return v.Default
	}
	return "patch"
}

// IsBackwardCompatible returns whether backward compatibility is enforced.
// Defaults to true when not set.
func (v *VersionPolicyConfig) IsBackwardCompatible() bool {
	if v == nil || v.BackwardCompatible == nil {
		return true
	}
	return *v.BackwardCompatible
}

// IsEnabled returns whether version policy checking is active.
func (v *VersionPolicyConfig) IsEnabled() bool {
	if v == nil {
		return false
	}
	return v.Enforcement != "" && v.Enforcement != "off"
}

// IntegrityConfig contains proof-of-verification enforcement settings.
type IntegrityConfig struct {
	// Enforcement controls whether proofs are required for status changes.
	// Values: "none" (no enforcement), "warn" (log warnings), "strict" (reject without proof).
	Enforcement string `yaml:"enforcement"`

	// TrustPolicy controls which verifier keys are accepted.
	// Values: "self", "team", "delegated", "web-of-trust".
	TrustPolicy string `yaml:"trust_policy"`

	// TrustedKeys maps verifier IDs to their HMAC key paths or inline keys.
	TrustedKeys map[string]string `yaml:"trusted_keys,omitempty"`
}

// DefaultConfig returns a configuration with sensible defaults.
func DefaultConfig() *Config {
	return &Config{
		RTMX: RTMXConfig{
			Database:        ".rtmx/database.csv",
			RequirementsDir: ".rtmx/requirements",
			Schema:          "core",
			Pytest: PytestConfig{
				MarkerPrefix:    "req",
				RegisterMarkers: true,
			},
			Phases: map[int]string{
				1: "Foundation",
				2: "Core Features",
				3: "Integration",
			},
			Agents: AgentsConfig{
				Claude: AgentConfig{
					Enabled:    true,
					ConfigPath: "CLAUDE.md",
				},
				Cursor: AgentConfig{
					Enabled:    false,
					ConfigPath: ".cursorrules",
				},
				Copilot: AgentConfig{
					Enabled:    false,
					ConfigPath: ".github/copilot-instructions.md",
				},
				TemplateDir: ".rtmx/templates/",
			},
			Adapters: AdaptersConfig{
				GitHub: GitHubConfig{
					Enabled:  false,
					TokenEnv: "GITHUB_TOKEN",
					Labels:   GitHubLabels{Requirement: "requirement"},
					StatusMapping: map[string]string{
						"open":   "MISSING",
						"closed": "COMPLETE",
					},
				},
				Jira: JiraConfig{
					Enabled:   false,
					TokenEnv:  "JIRA_API_TOKEN",
					EmailEnv:  "JIRA_EMAIL",
					IssueType: "Requirement",
				},
			},
			MCP: MCPConfig{
				Enabled: false,
				Port:    3000,
				Host:    "localhost",
			},
			Verify: VerifyConfig{
				AutoUpdate: true,
				Thresholds: ThresholdConfig{
					Warn: 5,
					Fail: 15,
				},
				AuditLog: true,
			},
			Completeness: CompletenessConfig{
				Policy: "simple",
			},
			Sync: SyncConfig{
				ConflictResolution: "manual",
				Remotes:            make(map[string]SyncRemote),
			},
			Auth: AuthConfig{
				Provider:     "zitadel",
				Scopes:       []string{"openid", "profile", "email"},
				CallbackPort: 8765,
			},
			Ziti: ZitiConfig{
				IdentityDir: "~/.rtmx/ziti",
				Services:    make(map[string]string),
			},
			Integrity: IntegrityConfig{
				Enforcement: "none",
				TrustPolicy: "self",
			},
		},
	}
}

// Load loads configuration from a file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read config file: %w", err)
	}

	config := DefaultConfig()
	if err := yaml.Unmarshal(data, config); err != nil {
		return nil, fmt.Errorf("failed to parse config file: %w", err)
	}

	return config, nil
}

// Save saves the configuration to a file.
func (c *Config) Save(path string) error {
	data, err := yaml.Marshal(c)
	if err != nil {
		return fmt.Errorf("failed to serialize config: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	if err := os.WriteFile(path, data, 0644); err != nil {
		return fmt.Errorf("failed to write config file: %w", err)
	}

	return nil
}

// FindConfig searches for a configuration file starting from the given path.
func FindConfig(startPath string) (string, error) {
	// Check common locations
	candidates := []string{
		".rtmx/config.yaml",
		"rtmx.yaml",
		"rtmx.yml",
	}

	// Search from start path upward
	dir := startPath
	for {
		for _, candidate := range candidates {
			path := filepath.Join(dir, candidate)
			if _, err := os.Stat(path); err == nil {
				return path, nil
			}
		}

		// Move to parent directory
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	return "", fmt.Errorf("no RTMX configuration found")
}

// ProjectRoot returns the directory a project's relative paths (test_module,
// requirement files) are anchored to: the directory holding the RTMX config,
// found by searching upward from startPath. With no config it is startPath.
func ProjectRoot(startPath string) string {
	path, err := FindConfig(startPath)
	if err != nil {
		return startPath
	}
	dir := filepath.Dir(path)
	if filepath.Base(dir) == ".rtmx" {
		return filepath.Dir(dir)
	}
	return dir
}

// WorkspaceRoots returns the roots of RTMX projects enclosing projectRoot (for
// example the monorepo root above a child project). References in a child's
// database may be written relative to such a root. It is empty for a
// top-level project.
func WorkspaceRoots(projectRoot string) []string {
	parent := filepath.Dir(projectRoot)
	if parent == projectRoot {
		return nil
	}
	path, err := FindConfig(parent)
	if err != nil {
		return nil
	}
	dir := filepath.Dir(path)
	if filepath.Base(dir) == ".rtmx" {
		dir = filepath.Dir(dir)
	}
	if dir == projectRoot {
		return nil
	}
	return []string{dir}
}

// WorkspaceMemberRoots returns absolute directories of workspace.projects
// listed in the RTMX config at projectRoot. Paths that escape projectRoot
// are omitted.
func WorkspaceMemberRoots(projectRoot string) []string {
	cfg, err := LoadFromDir(projectRoot)
	if err != nil || cfg == nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, p := range cfg.RTMX.Workspace.Projects {
		rel := strings.TrimSpace(p.Path)
		if rel == "" {
			continue
		}
		abs := rel
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(projectRoot, filepath.FromSlash(rel))
		}
		abs = filepath.Clean(abs)
		rootAbs, err := filepath.Abs(projectRoot)
		if err != nil {
			continue
		}
		relToRoot, err := filepath.Rel(rootAbs, abs)
		if err != nil || relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
			continue
		}
		if seen[abs] {
			continue
		}
		seen[abs] = true
		out = append(out, abs)
	}
	return out
}

// ResolverFallbacks is the search list after the project root: enclosing
// workspace roots, then workspace member roots (REQ-MONO-072a).
func ResolverFallbacks(projectRoot string) []string {
	var out []string
	seen := map[string]bool{filepath.Clean(projectRoot): true}
	add := func(paths []string) {
		for _, p := range paths {
			c := filepath.Clean(p)
			if seen[c] {
				continue
			}
			seen[c] = true
			out = append(out, c)
		}
	}
	add(WorkspaceRoots(projectRoot))
	add(WorkspaceMemberRoots(projectRoot))
	for _, ws := range WorkspaceRoots(projectRoot) {
		add(WorkspaceMemberRoots(ws))
	}
	return out
}

// LoadFromDir loads configuration from the given directory.
func LoadFromDir(dir string) (*Config, error) {
	path, err := FindConfig(dir)
	if err != nil {
		// Return default config if no config file found
		return DefaultConfig(), nil
	}

	return Load(path)
}

// DatabasePath returns the resolved database path.
func (c *Config) DatabasePath(baseDir string) string {
	if filepath.IsAbs(c.RTMX.Database) {
		return c.RTMX.Database
	}
	return filepath.Join(baseDir, c.RTMX.Database)
}

// RequirementsPath returns the resolved requirements directory path.
func (c *Config) RequirementsPath(baseDir string) string {
	if filepath.IsAbs(c.RTMX.RequirementsDir) {
		return c.RTMX.RequirementsDir
	}
	return filepath.Join(baseDir, c.RTMX.RequirementsDir)
}

// PhaseDescription returns the description for a phase number.
func (c *Config) PhaseDescription(phase int) string {
	if desc, ok := c.RTMX.Phases[phase]; ok {
		return desc
	}
	return fmt.Sprintf("Phase %d", phase)
}
