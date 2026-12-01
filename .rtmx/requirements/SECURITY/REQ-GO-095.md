# REQ-GO-095: Dedicated runner account key isolation

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-076b

## Description

The verification broker daemon SHALL drop privileges to a dedicated unprivileged
runner account (`rtmx-runner`) before executing repository code so repository
tests cannot read the Ed25519 signing key. Starting without `--runner-user` or
an explicit `--unsafe-same-user-runner` opt-out is refused.

## Acceptance Criteria

- [x] Daemon refuses to start without `--runner-user` or explicit `--unsafe-same-user-runner`
- [x] Running as a non-root user with `--runner-user` is refused
- [x] Verified by `internal/broker/isolation_test.go::TestDaemonRefusesToStartWithoutARunnerAccount`
