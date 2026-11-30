//go:build windows

package broker

// CheckPath is not implemented on Windows: the isolation design (REQ-MONO-076)
// does not cover it yet, and the broker documents that.
func (p TrustPolicy) CheckPath(kind, path string) error { return nil }
