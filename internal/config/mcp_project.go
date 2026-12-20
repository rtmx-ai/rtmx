package config

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// MCP bind sources for rtmx mcp-server project resolution (REQ-MONO-071a).
const (
	MCPBindProject = "project"
	MCPBindEnv     = "env"
	MCPBindRoots   = "roots"
	MCPBindCwd     = "cwd"
)

// Observable MCP binding sources named by REQ-MONO-071b.
const (
	MCPBindSourceFlag     = "flag"
	MCPBindSourceEnv      = "env"
	MCPBindSourceRoots    = "roots"
	MCPBindSourceAncestor = "ancestor"
)

// ObservableMCPBindSource maps an internal bind source to the public label
// printed at startup and returned by the health tool.
func ObservableMCPBindSource(source string) string {
	switch source {
	case MCPBindProject, MCPBindSourceFlag:
		return MCPBindSourceFlag
	case MCPBindEnv:
		return MCPBindSourceEnv
	case MCPBindRoots:
		return MCPBindSourceRoots
	case MCPBindCwd, MCPBindSourceAncestor:
		return MCPBindSourceAncestor
	default:
		return source
	}
}

// FormatMCPBinding is the diagnostic line for a resolved MCP project bind.
func FormatMCPBinding(b *MCPProjectBinding) string {
	if b == nil {
		return ""
	}
	return fmt.Sprintf("project: %s database: %s source: %s", b.Root, b.DBPath, ObservableMCPBindSource(b.Source))
}

// MCPProjectInput is the resolution chain for MCP project binding.
// Order: --project, RTMX_PROJECT, MCP roots (when RootsSet), then ancestor of Cwd.
type MCPProjectInput struct {
	ProjectFlag string
	EnvProject  string
	Roots       []string
	RootsSet    bool
	Cwd         string
}

// MCPProjectBinding is a resolved RTMX project for the MCP server.
type MCPProjectBinding struct {
	Root   string
	DBPath string
	Config *Config
	Source string
}

// ResolveMCPProject binds an RTMX project. It never falls back to the home
// directory or to a previously used project. Explicit flag and env values that
// do not contain RTMX config fail closed instead of continuing the chain.
func ResolveMCPProject(in MCPProjectInput) (*MCPProjectBinding, error) {
	cwd := in.Cwd
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("failed to get working directory: %w", err)
		}
	}

	if strings.TrimSpace(in.ProjectFlag) != "" {
		return bindMCPProjectDir(in.ProjectFlag, cwd, MCPBindProject)
	}
	if strings.TrimSpace(in.EnvProject) != "" {
		return bindMCPProjectDir(in.EnvProject, cwd, MCPBindEnv)
	}
	if in.RootsSet {
		for _, root := range in.Roots {
			dir, err := mcpRootToDir(root)
			if err != nil {
				continue
			}
			b, err := bindMCPProjectDir(dir, cwd, MCPBindRoots)
			if err == nil {
				return b, nil
			}
		}
	}
	if b, err := bindMCPProjectDir(cwd, cwd, MCPBindCwd); err == nil {
		return b, nil
	}

	return nil, fmt.Errorf("rtmx mcp-server: no RTMX project resolved from cwd %s; pass --project <dir> or set RTMX_PROJECT", cwd)
}

func bindMCPProjectDir(dir, cwd, source string) (*MCPProjectBinding, error) {
	if dir == "" {
		return nil, fmt.Errorf("empty project directory")
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(cwd, dir)
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("project %s: %w", abs, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("project %s is not a directory", abs)
	}
	cfgPath, err := FindConfig(abs)
	if err != nil {
		return nil, fmt.Errorf("no RTMX configuration found under %s", abs)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		return nil, err
	}
	root := ProjectRoot(abs)
	return &MCPProjectBinding{
		Root:   root,
		DBPath: cfg.DatabasePath(root),
		Config: cfg,
		Source: source,
	}, nil
}

func mcpRootToDir(root string) (string, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return "", fmt.Errorf("empty root")
	}
	if strings.HasPrefix(root, "file:") {
		u, err := url.Parse(root)
		if err != nil {
			return "", err
		}
		p, err := url.PathUnescape(u.Path)
		if err != nil {
			return "", err
		}
		if runtime.GOOS == "windows" {
			// Accept both file:///C:/path and the non-canonical file://C:/path
			// form some hosts emit.
			if host := u.Host; len(host) == 2 && host[1] == ':' {
				p = host + p
			}
			if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
				p = p[1:]
			}
		}
		if p == "" {
			return "", fmt.Errorf("file URI has no path: %s", root)
		}
		return filepath.FromSlash(p), nil
	}
	return root, nil
}
