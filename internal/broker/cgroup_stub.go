//go:build !linux

package broker

// Default ceilings kept for Config symmetry on non-Linux (REQ-MONO-077b).
const (
	DefaultMaxMemoryBytes int64 = 512 << 20
	DefaultMaxPIDs              = 256
)

type runCgroup struct{}

func startRunCgroup(pid int, lim runLimits) (*runCgroup, error) {
	_ = pid
	_ = lim
	return nil, nil
}

func (c *runCgroup) destroy() {}
