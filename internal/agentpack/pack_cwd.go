package agentpack

import (
	"fmt"
	"os"
	"path/filepath"
)

// PackMCPRelPaths are marketplace MCP files that must stay cwd-free.
var PackMCPRelPaths = []string{
	filepath.Join("plugins", "rtmx", "mcp.json"),
	filepath.Join("plugins", "claude-rtmx", ".mcp.json"),
	filepath.Join("plugins", "cursor-rtmx", "mcp.json"),
	filepath.Join("internal", "agentpack", "mcp.json"),
}

// ValidatePackNoCwd fails when any shipped pack MCP file sets cwd.
func ValidatePackNoCwd(root string) error {
	found := 0
	for _, rel := range PackMCPRelPaths {
		path := filepath.Join(root, rel)
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		found++
		if err := RejectPackCwd(data); err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if findings := AbsoluteCwdFindings(data); len(findings) > 0 {
			return fmt.Errorf("%s: absolute cwd %s", rel, findings[0])
		}
	}
	if found == 0 {
		return fmt.Errorf("no pack mcp.json files under %s", root)
	}
	return nil
}
