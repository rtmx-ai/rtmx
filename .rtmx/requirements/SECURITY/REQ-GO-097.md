# REQ-GO-097: Root-owned TrustPolicy enforcement

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-076d

## Description

The verification broker SHALL enforce `TrustPolicy` on executables, registry
files, and catalog entries so developer-owned or developer-writable paths are
refused before any command executes.

## Acceptance Criteria

- [x] Developer-owned executables are refused without executing anything
- [x] PATH-resolved tools are checked against `TrustPolicy`
- [x] Verified by `internal/broker/trust_wiring_test.go::TestRunRefusesADeveloperOwnedToolAndExecutesNothing`
