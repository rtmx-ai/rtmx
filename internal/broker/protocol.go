package broker

import (
	"fmt"
	"strings"
)

// Broker wire protocol versions (REQ-MONO-075a/075b). The version is the
// integer field "v" on requests and responses. A message with no "v" is
// protocol 0, the original unnumbered form, which stays supported.
const (
	// ProtocolVersion is the highest wire version this build speaks.
	ProtocolVersion = 1

	// Stable machine-readable error codes (broker-wire-v1.json).
	CodeUnsupportedVersion = "unsupported_version"
	CodeBadRequest         = "bad_request"
)

// SupportedProtocolVersions lists every wire version this build speaks, in
// ascending order. The support window is the current and previous generation:
// 0 is kept until a major release removes it.
func SupportedProtocolVersions() []int { return []int{0, 1} }

func supportsProtocol(v int) bool {
	for _, s := range SupportedProtocolVersions() {
		if s == v {
			return true
		}
	}
	return false
}

func joinVersions(vs []int) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = fmt.Sprint(v)
	}
	return strings.Join(parts, ", ")
}

// highestCommonVersion picks the best version both sides list, or false.
func highestCommonVersion(theirs []int) (int, bool) {
	best, found := 0, false
	for _, v := range theirs {
		if supportsProtocol(v) && (!found || v > best) {
			best, found = v, true
		}
	}
	return best, found
}

// unsupportedVersionError is the daemon's answer to a version it does not list.
func unsupportedVersionResponse(requested int) WireResponse {
	return WireResponse{
		V:                 ProtocolVersion,
		Error:             fmt.Sprintf("unsupported protocol version %d; this broker supports %s; upgrade or downgrade the client to match", requested, joinVersions(SupportedProtocolVersions())),
		Code:              CodeUnsupportedVersion,
		SupportedVersions: SupportedProtocolVersions(),
	}
}

// noCommonVersionError is the client's failure when the daemon shares no
// version with it. The remedy names both lists so either side can be fixed.
func noCommonVersionError(daemon []int) error {
	return fmt.Errorf("verify: the broker speaks protocol %s but this rtmx speaks %s; upgrade rtmx (or run `%s` to upgrade the broker) so they share a version",
		joinVersions(daemon), joinVersions(SupportedProtocolVersions()), BrokerInstallHint)
}

// Operations a request can name. Omitted means OpVerify (REQ-MONO-075f).
const (
	OpVerify = "verify"
	OpHello  = "hello"
)

// Daemon modes reported by hello.
const (
	ModeFixed           = "fixed"
	ModeRegistry        = "registry"
	ModeRegistryCatalog = "registry+catalog"
)

// DaemonInfo is the identity a daemon reports in a hello response. It comes
// from the build and the daemon's own flags, never from the request.
type DaemonInfo struct {
	Version string `json:"version"`
	Mode    string `json:"mode"`
	// Isolation is how the daemon contains repository code: "runner-account" or
	// "same-user" (REQ-MONO-076b). Absent from daemons that predate it.
	Isolation string `json:"isolation,omitempty"`
}

// DaemonStatus is what a client learns from hello.
type DaemonStatus struct {
	Version           string
	Mode              string
	Isolation         string
	SupportedVersions []int
	// Legacy means the daemon predates hello: it is older than this client
	// and reports nothing about itself.
	Legacy bool
}

// helloRequest is the whole of a hello message: it carries nothing else, so
// there is nothing for the daemon to take from the client.
type helloRequest struct {
	V  int    `json:"v"`
	Op string `json:"op"`
}

// Hello asks the daemon at socketPath to identify itself. It needs no
// privilege. A daemon that predates hello is reported as Legacy, not as an
// error, so callers can warn and offer repair.
func Hello(socketPath string) (*DaemonStatus, error) {
	if socketPath == "" {
		socketPath = DefaultBrokerSocket()
	}
	resp, err := roundTrip(socketPath, helloRequest{V: ProtocolVersion, Op: OpHello})
	if err != nil {
		return nil, err
	}
	if resp.OK && resp.Daemon != nil {
		return &DaemonStatus{Version: resp.Daemon.Version, Mode: resp.Daemon.Mode, Isolation: resp.Daemon.Isolation, SupportedVersions: resp.SupportedVersions}, nil
	}
	supported := resp.SupportedVersions
	if len(supported) == 0 {
		supported = []int{0}
	}
	return &DaemonStatus{Legacy: true, SupportedVersions: supported}, nil
}

func maxVersion(vs []int) int {
	m := 0
	for _, v := range vs {
		if v > m {
			m = v
		}
	}
	return m
}

// Compatibility returns a one-line warning when the daemon and this rtmx do
// not match, or "" when they do. Older and newer are judged by the wire
// versions each side speaks, since release strings are not ordered.
func (d DaemonStatus) Compatibility() string {
	switch top := maxVersion(d.SupportedVersions); {
	case d.Legacy:
		return fmt.Sprintf("the broker is older than this rtmx and does not report its version; run `%s` or `rtmx broker upgrade` to replace it", BrokerInstallHint)
	case top < ProtocolVersion:
		return fmt.Sprintf("the broker (version %s) speaks protocol %s but this rtmx speaks up to %d; run `rtmx broker upgrade` to replace it", d.Version, joinVersions(d.SupportedVersions), ProtocolVersion)
	case top > ProtocolVersion:
		return fmt.Sprintf("the broker (version %s) speaks protocol %s, newer than this rtmx (up to %d); upgrade rtmx", d.Version, joinVersions(d.SupportedVersions), ProtocolVersion)
	}
	return ""
}

// IsolationWarning is non-empty when the daemon does not keep repository test
// code away from its signing key: a same-user daemon, or one old enough not to
// say (REQ-MONO-076b).
func (s DaemonStatus) IsolationWarning() string {
	if s.Isolation == string(IsolationRunnerAccount) {
		return ""
	}
	return "this daemon does not isolate test code from its signing key: code in a verified repository " +
		"can read the key and forge attestations, so an attestation from it attests only that tests passed on this machine, " +
		"not that the command was unmodified. Run `sudo rtmx broker upgrade` to install the isolated daemon"
}
