# REQ-GO-099: Strict runner PATH, env denylist, relative-path, shebang, and Xcode-shim hardening

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-077a

## Description

In strict mode (`TrustPolicy` active), the broker SHALL filter every `PATH`
directory through `TrustPolicy`, refuse security-sensitive overrides (`PATH`,
`LD_*`, `DYLD_*`, `DEVELOPER_DIR`, `GOTOOLCHAIN`) in `runner.Env`, reject
relative `argv[0]` values or symlinks escaping the snapshot, validate `#!`
shebang interpreters (including `/usr/bin/env <tool>`), and verify the resolved
backing binary behind macOS `/usr/bin` Xcode shims.

## Acceptance Criteria

- [x] `runnerEnv` strips untrusted directories from `PATH` in strict mode
- [x] `runner.Env` rejects `PATH`, `LD_*`, `DYLD_*`, `DEVELOPER_DIR`, and `GOTOOLCHAIN`
- [x] Relative `argv[0]` escaping `runDir`, escaping symlinks, and untrusted shebang interpreters are refused
- [x] macOS `/usr/bin` Xcode shims resolving to untrusted targets are refused
- [x] Verified by `internal/broker/runner_env_hardening_test.go::TestRunnerPathEnvDenylistAndShimHardening`
