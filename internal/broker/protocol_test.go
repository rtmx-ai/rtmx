package broker

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rtmx-ai/rtmx/pkg/rtmx"
)

var sockSeq atomic.Int64

func shortSock(t *testing.T, tag string) string {
	t.Helper()
	// A counter, not the clock: two sockets made in the same clock slice used
	// to collide and made unrelated tests flaky.
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("rtmx-%s-%d-%d.sock", tag, os.Getpid(), sockSeq.Add(1)))
	t.Cleanup(func() { _ = os.Remove(sock) })
	return sock
}

// startFixedBroker runs a real daemon in fixed-command mode over a repository
// that already holds the commit, and returns its socket and a commit to verify.
func startFixedBroker(t *testing.T) (sock, sha string) {
	t.Helper()
	sock, sha, _ = startFixedBrokerKey(t)
	return sock, sha
}

// startFixedBrokerKey is startFixedBroker that also returns the daemon's
// public key, for tests that verify what it signs.
func startFixedBrokerKey(t *testing.T) (sock, sha string, pub ed25519.PublicKey) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix socket protocol")
	}
	dir, sha := gitRepo(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sock = shortSock(t, "wire")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() {
		_ = Serve(ctx, ServeConfig{SocketPath: sock, WorkDir: dir, Command: okCommand(), Key: priv, AllowSameUserRunner: true})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !SocketReachable(sock) {
		if time.Now().After(deadline) {
			t.Fatal("broker socket never became reachable")
		}
		time.Sleep(20 * time.Millisecond)
	}
	return sock, sha, pub
}

// exchange sends raw bytes as one request and returns the decoded response
// object (nil when the daemon closed the connection without answering).
func exchange(t *testing.T, sock string, raw string) map[string]any {
	t.Helper()
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(conn, raw); err != nil {
		t.Fatal(err)
	}
	if uc, ok := conn.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	var out map[string]any
	if err := json.NewDecoder(conn).Decode(&out); err != nil {
		return nil
	}
	return out
}

func validReq(sha string, extra string) string {
	return fmt.Sprintf(`{%s"requirement_id":"REQ-MONO-075b","commit_sha":%q,"gate":{"TestsPassed":1}}`, extra, sha)
}

func TestV0RequestWithNoVersionWorksAgainstANewDaemon(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075b")

	sock, sha := startFixedBroker(t)
	resp := exchange(t, sock, validReq(sha, ""))
	if resp["ok"] != true {
		t.Fatalf("v0 request refused: %v", resp)
	}
	if _, has := resp["v"]; has {
		t.Fatalf("a v0 exchange must be answered in the v0 shape (no v): %v", resp)
	}
}

func TestV1RequestIsAnsweredAtV1(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075b")

	sock, sha := startFixedBroker(t)
	resp := exchange(t, sock, validReq(sha, `"v":1,`))
	if resp["ok"] != true || resp["v"] != float64(1) {
		t.Fatalf("v1 exchange: %v", resp)
	}
}

func TestUnsupportedVersionIsAnsweredWithTheSupportedList(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075b")

	sock, sha := startFixedBroker(t)
	for _, v := range []string{"99", "2", "-1"} {
		resp := exchange(t, sock, validReq(sha, `"v":`+v+`,`))
		if resp["ok"] != false || resp["code"] != "unsupported_version" {
			t.Fatalf("v=%s: %v", v, resp)
		}
		list, _ := resp["supported_versions"].([]any)
		if len(list) != 2 || list[0] != float64(0) || list[1] != float64(1) {
			t.Fatalf("v=%s supported_versions = %v, want [0 1]", v, resp["supported_versions"])
		}
		msg, _ := resp["error"].(string)
		if !strings.Contains(msg, v) || !strings.Contains(msg, "0, 1") {
			t.Fatalf("v=%s: error should name the requested and supported versions: %q", v, msg)
		}
	}
}

// The daemon is a root-owned service: malformed input must be refused cleanly
// and must never take it down or poison later requests.
func TestMalformedRequestsAreRefusedAndTheDaemonKeepsServing(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075a")
	rtmx.Req(t, "REQ-MONO-075b")

	sock, sha := startFixedBroker(t)
	bad := map[string]string{
		"empty":                  "",
		"truncated":              `{"requirement_id":"REQ-X","commit_sha":"`,
		"not an object":          `[]`,
		"scalar":                 `42`,
		"wrong type commit":      `{"requirement_id":"REQ-X","commit_sha":5}`,
		"wrong type ids":         `{"requirement_ids":"REQ-X","commit_sha":"0123456789abcdef0123456789abcdef01234567"}`,
		"wrong type gate":        `{"requirement_id":"REQ-X","commit_sha":"0123456789abcdef0123456789abcdef01234567","gate":[]}`,
		"string version":         `{"v":"1","requirement_id":"REQ-X","commit_sha":"0123456789abcdef0123456789abcdef01234567"}`,
		"fractional version":     `{"v":1.5,"requirement_id":"REQ-X","commit_sha":"0123456789abcdef0123456789abcdef01234567"}`,
		"overflowing version":    `{"v":1e30,"requirement_id":"REQ-X","commit_sha":"0123456789abcdef0123456789abcdef01234567"}`,
		"pack not base64":        `{"requirement_id":"REQ-X","commit_sha":"0123456789abcdef0123456789abcdef01234567","pack":"%%%"}`,
		"binary garbage":         "\x00\x01\x02\xff\xfe",
		"v1 without commit":      `{"v":1,"requirement_id":"REQ-X"}`,
		"v1 without requirement": `{"v":1,"commit_sha":"0123456789abcdef0123456789abcdef01234567"}`,
	}
	for name, raw := range bad {
		resp := exchange(t, sock, raw)
		if resp != nil && resp["ok"] != false {
			t.Errorf("%s: accepted: %v", name, resp)
		}
	}
	// Decode failures carry the stable code so clients can tell them apart.
	if resp := exchange(t, sock, `{"requirement_id":"REQ-X","commit_sha":5}`); resp == nil || resp["code"] != "bad_request" {
		t.Errorf("wrong-type request should be code bad_request: %v", resp)
	}
	// Still alive and correct afterwards.
	if resp := exchange(t, sock, validReq(sha, `"v":1,`)); resp["ok"] != true {
		t.Fatalf("daemon stopped serving after malformed input: %v", resp)
	}
}

func TestNewClientAgainstARealDaemonReportsTheNegotiatedVersion(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075b")

	sock, sha := startFixedBroker(t)
	res, err := DialSubmit(sock, Request{RequirementID: "REQ-MONO-075b", CommitSHA: sha, Gate: GateResult{TestsPassed: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if res.ProtocolVersion != 1 {
		t.Fatalf("ProtocolVersion = %d, want 1", res.ProtocolVersion)
	}
}

// fakeDaemon answers each request with handle and records what versions it saw.
type fakeDaemon struct {
	sock string
	mu   sync.Mutex
	seen []any // the "v" of each request, nil when absent
}

func startFakeDaemon(t *testing.T, handle func(req map[string]any) any) *fakeDaemon {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix socket protocol")
	}
	d := &fakeDaemon{sock: shortSock(t, "fake")}
	ln, err := net.Listen("unix", d.sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				var req map[string]any
				if err := json.NewDecoder(conn).Decode(&req); err != nil {
					return
				}
				d.mu.Lock()
				d.seen = append(d.seen, req["v"])
				d.mu.Unlock()
				_ = json.NewEncoder(conn).Encode(handle(req))
			}()
		}
	}()
	return d
}

func okRecordBody() map[string]any {
	return map[string]any{
		"requirement_id": "REQ-MONO-075b",
		"commit_sha":     "0123456789abcdef0123456789abcdef01234567",
		"command":        "true",
		"output_hash":    strings.Repeat("a", 64),
		"signature":      "AAAA",
	}
}

func TestNewClientAgainstALegacyDaemonStillWorksAndReportsV0(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075b")

	// A pre-negotiation daemon decodes into a struct that has no v and answers
	// in the v0 shape.
	d := startFakeDaemon(t, func(map[string]any) any {
		return map[string]any{"ok": true, "attestation": okRecordBody()}
	})
	res, err := DialSubmit(d.sock, Request{RequirementID: "REQ-MONO-075b", CommitSHA: "0123456789abcdef0123456789abcdef01234567"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ProtocolVersion != 0 {
		t.Fatalf("ProtocolVersion = %d, want 0 for a daemon that does not negotiate", res.ProtocolVersion)
	}
	if res.Attestation == nil {
		t.Fatal("legacy daemon response lost its attestation")
	}
}

func TestClientRetriesAtTheHighestCommonVersion(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075b")

	d := startFakeDaemon(t, func(req map[string]any) any {
		if _, has := req["v"]; has {
			return map[string]any{"v": 2, "ok": false, "code": "unsupported_version",
				"error": "unsupported protocol version", "supported_versions": []int{0, 2}}
		}
		return map[string]any{"ok": true, "attestation": okRecordBody()}
	})
	res, err := DialSubmit(d.sock, Request{RequirementID: "REQ-MONO-075b", CommitSHA: "0123456789abcdef0123456789abcdef01234567"})
	if err != nil {
		t.Fatalf("client should fall back to v0: %v", err)
	}
	if res.ProtocolVersion != 0 {
		t.Fatalf("ProtocolVersion = %d, want 0", res.ProtocolVersion)
	}
	if len(d.seen) != 2 || d.seen[0] != float64(1) || d.seen[1] != nil {
		t.Fatalf("versions offered = %v, want [1, absent]", d.seen)
	}
}

func TestClientFailsWithARemedyWhenNoVersionIsShared(t *testing.T) {
	rtmx.Req(t, "REQ-MONO-075b")

	d := startFakeDaemon(t, func(map[string]any) any {
		return map[string]any{"v": 3, "ok": false, "code": "unsupported_version",
			"error": "unsupported protocol version", "supported_versions": []int{2, 3}}
	})
	_, err := DialSubmit(d.sock, Request{RequirementID: "REQ-MONO-075b", CommitSHA: "0123456789abcdef0123456789abcdef01234567"})
	if err == nil {
		t.Fatal("expected an error: no shared protocol version")
	}
	msg := err.Error()
	for _, want := range []string{"2, 3", "0, 1", "upgrade rtmx"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error should mention %q: %s", want, msg)
		}
	}
	if len(d.seen) != 1 {
		t.Fatalf("client must not retry when no common version exists: %v", d.seen)
	}
}

// startRawDaemon replays body verbatim as its answer to every request.
func startRawDaemon(t *testing.T, body []byte) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("unix socket protocol")
	}
	sock := shortSock(t, "raw")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				var req map[string]any
				_ = json.NewDecoder(conn).Decode(&req)
				_, _ = conn.Write(body)
			}()
		}
	}()
	return sock
}
