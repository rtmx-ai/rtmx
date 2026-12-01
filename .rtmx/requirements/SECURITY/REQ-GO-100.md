# REQ-GO-100: Broker run timeout, capped output, UID-wide cleanup, and runSpace quotas

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-077b

## Description

The broker SHALL enforce administrator-configured execution timeout, combined
stdout/stderr byte cap, `runSpace` disk and entry-count quotas, and process
group plus UID-wide `rtmx-runner` cleanup on every exit so runaway, noisy, or
`setsid()`/double-forked descendants cannot exhaust daemon resources or outlive
the run. No attestation is signed when any bound is breached.

## Acceptance Criteria

- [x] Commands exceeding `--run-timeout` have their process group terminated and emit no attestation
- [x] Commands exceeding `--max-output-bytes` terminate cleanly with strictly bounded memory and emit no attestation
- [x] Commands exceeding `--max-runspace-bytes` or `--max-runspace-files` terminate cleanly and emit no attestation
- [x] UID-wide runner sweep refuses UID 0 and sweeps `rtmx-runner` when running isolated as root
- [x] All limits are daemon-configured only and never accepted from client socket requests
- [x] Verified by `internal/broker/limits_test.go::TestBrokerEnforcesTimeoutOutputCapAndRunnerContainment`
