#!/bin/sh
# Repair the packaged verification broker after deb/rpm install or upgrade
# (REQ-MONO-069j / REQ-MONO-071i). Runs as root in the package manager
# context. Legacy, degraded, or unreachable installs converge on the shared
# repair path. If repair fails, first `rtmx verify` elevates once as a fallback.
set -e
echo "rtmx: verification broker binary installed at /usr/bin/verify"
if command -v rtmx >/dev/null 2>&1; then
  echo "rtmx: repairing broker via repair"
  if ! rtmx broker repair --yes; then
    echo "rtmx: broker repair deferred; first rtmx verify will elevate once" >&2
  fi
else
  echo "rtmx: rtmx not on PATH during postinstall; repair with: sudo rtmx broker repair" >&2
fi
