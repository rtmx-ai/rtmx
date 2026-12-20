package cmd

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/rtmx-ai/rtmx/internal/agentpack"
)

var emitPinName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

type emitPin struct {
	Name string
	Dir  string
}

type emitServer struct {
	Name    string
	Command string
	Args    []string
	Cwd     string
	Pin     string
}

func parseEmitPins(raw []string) ([]emitPin, error) {
	out := make([]emitPin, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		item = strings.TrimSpace(item)
		name, dir, ok := strings.Cut(item, "=")
		name = strings.TrimSpace(name)
		dir = strings.TrimSpace(dir)
		if !ok || name == "" || dir == "" {
			return nil, fmt.Errorf("--pin wants name=dir, got %q", item)
		}
		if !emitPinName.MatchString(name) {
			return nil, fmt.Errorf("--pin name %q must be letters, digits, dot, underscore, or hyphen", name)
		}
		if seen[name] {
			return nil, fmt.Errorf("duplicate --pin name %q", name)
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, fmt.Errorf("--pin %s: %w", name, err)
		}
		seen[name] = true
		out = append(out, emitPin{Name: name, Dir: abs})
	}
	return out, nil
}

func emitServers(srv agentpack.Server) ([]emitServer, error) {
	pins, err := parseEmitPins(emitPins)
	if err != nil {
		return nil, err
	}
	if len(pins) == 0 {
		return []emitServer{{
			Name:    "rtmx",
			Command: srv.Command,
			Args:    append([]string(nil), srv.Args...),
		}}, nil
	}
	out := make([]emitServer, 0, len(pins)+1)
	pinnedRtmx := false
	for _, pin := range pins {
		if pin.Name == "rtmx" {
			pinnedRtmx = true
		}
		out = append(out, emitServer{
			Name:    pin.Name,
			Command: srv.Command,
			Args:    append([]string(nil), srv.Args...),
			Cwd:     pin.Dir,
			Pin:     pin.Name,
		})
	}
	if !pinnedRtmx {
		out = append([]emitServer{{
			Name:    "rtmx",
			Command: srv.Command,
			Args:    append([]string(nil), srv.Args...),
		}}, out...)
	}
	return out, nil
}

type jsonEmitServer struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
	Cwd     string   `json:"cwd,omitempty"`
	RtmxPin string   `json:"rtmxPin,omitempty"`
}

func jsonMCPServers(servers []emitServer) map[string]jsonEmitServer {
	out := make(map[string]jsonEmitServer, len(servers))
	for _, srv := range servers {
		out[srv.Name] = jsonEmitServer{
			Command: srv.Command,
			Args:    srv.Args,
			Cwd:     srv.Cwd,
			RtmxPin: srv.Pin,
		}
	}
	return out
}
