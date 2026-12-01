//go:build !darwin

package broker

// resolveShimTarget is a no-op outside macOS, where /usr/bin does not carry
// xcode-select shims. A variable so unit tests can exercise shim validation on
// every Unix platform (REQ-MONO-077a).
var resolveShimTarget = func(string) (string, bool, error) {
	return "", false, nil
}
