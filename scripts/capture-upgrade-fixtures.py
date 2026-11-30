#!/usr/bin/env python3
"""Capture upgrade fixtures from a released verify daemon (REQ-MONO-075g).

Runs the given release's real `verify` binary on a private socket, sends the
request that release's client would have sent, and saves the real request,
response and signed record under internal/broker/testdata/upgrade/<label>/.
Current code must keep accepting these forever (see upgrade_fixtures_test.go).

Usage:
  scripts/capture-upgrade-fixtures.py <label> <path-to-release-verify-binary> \
      [-- <daemon flags for the release's fixed command>]

Example (2.0.4 from Homebrew):
  scripts/capture-upgrade-fixtures.py 2.0.4 \
      /usr/local/Cellar/rtmx/2.0.4/libexec/rtmx/verify

The signing key is derived from a public label and signs nothing real. It
needs no privilege and touches nothing outside a temporary directory.
"""

from __future__ import annotations

import base64
import hashlib
import json
import os
import socket
import subprocess
import sys
import tempfile
import time
from pathlib import Path

from cryptography.hazmat.primitives import serialization
from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PrivateKey

REQUEST = {
    # The shape the release's client marshals: no v, no op, no repo_id.
    "requirement_id": "REQ-FIXTURE-001",
    "commit_sha": "",  # filled with the capture repository's HEAD
    "gate": {
        "TestsPassed": 1,
        "TestsFailed": 0,
        "TestsSkipped": 0,
        "EmptyBody": False,
        "ZeroAssertions": False,
    },
}


def run(*args: str, cwd: Path) -> str:
    return subprocess.run(args, cwd=cwd, check=True, capture_output=True, text=True).stdout.strip()


def main() -> int:
    if len(sys.argv) < 3:
        print(__doc__)
        return 2
    label, verify = sys.argv[1], sys.argv[2]
    extra = sys.argv[4:] if len(sys.argv) > 3 and sys.argv[3] == "--" else []
    out_dir = Path(__file__).resolve().parent.parent / "internal/broker/testdata/upgrade" / label
    out_dir.mkdir(parents=True, exist_ok=True)

    with tempfile.TemporaryDirectory(prefix="rtmx-capture-") as tmp_s:
        tmp = Path(tmp_s)
        repo = tmp / "repo"
        repo.mkdir()
        run("git", "init", "-q", cwd=repo)
        run("git", "config", "user.email", "fixture@example.com", cwd=repo)
        run("git", "config", "user.name", "fixture", cwd=repo)
        (repo / "ok.sh").write_text("#!/bin/sh\necho ok\n")
        (repo / "ok.sh").chmod(0o755)
        run("git", "add", "ok.sh", cwd=repo)
        run("git", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "fixture", cwd=repo)
        sha = run("git", "rev-parse", "HEAD", cwd=repo)

        seed = hashlib.sha256(f"rtmx upgrade fixture key {label} (test only)".encode()).digest()
        priv = Ed25519PrivateKey.from_private_bytes(seed)
        pub_raw = priv.public_key().public_bytes(
            serialization.Encoding.Raw, serialization.PublicFormat.Raw
        )
        key_path = tmp / "verify.key"
        key_path.write_bytes(seed + pub_raw)  # the daemon's 64-byte seed||public layout

        sock_path = f"/tmp/rtmx-cap-{os.getpid()}.sock"
        flags = extra or ["-command", "sh", "-command", "./ok.sh"]
        daemon = subprocess.Popen(
            [verify, "-socket", sock_path, "-key", str(key_path), "-workdir", str(repo), *flags],
            stdout=subprocess.PIPE,
            stderr=subprocess.STDOUT,
        )
        try:
            for _ in range(100):
                if os.path.exists(sock_path):
                    break
                time.sleep(0.05)
            else:
                print("daemon never opened its socket", file=sys.stderr)
                return 1

            request = json.loads(json.dumps(REQUEST))
            request["commit_sha"] = sha
            body = json.dumps(request, separators=(",", ":")).encode() + b"\n"
            with socket.socket(socket.AF_UNIX) as s:
                s.connect(sock_path)
                s.sendall(body)
                s.shutdown(socket.SHUT_WR)
                raw = b""
                while chunk := s.recv(65536):
                    raw += chunk
        finally:
            daemon.terminate()
            daemon.wait(timeout=10)
            if os.path.exists(sock_path):
                os.unlink(sock_path)

        response = json.loads(raw)
        if not response.get("ok"):
            print(f"daemon refused the request: {response}", file=sys.stderr)
            return 1

        (out_dir / "request.json").write_bytes(body)
        (out_dir / "response.json").write_bytes(raw)
        (out_dir / "record.json").write_text(
            json.dumps(response["attestation"], indent=2) + "\n"
        )
        (out_dir / "manifest.json").write_text(
            json.dumps(
                {
                    "release": label,
                    "captured_from": "the release's own verify daemon, run unprivileged on a private socket",
                    "public_key": base64.b64encode(pub_raw).decode(),
                    "note": "request.json is the request that release's client marshals; response.json and record.json are the daemon's real answer. The key is derived from a public label and signs nothing real.",
                },
                indent=2,
            )
            + "\n"
        )
    print(f"captured {label}: {sorted(p.name for p in out_dir.iterdir())}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
