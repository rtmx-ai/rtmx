# REQ-GO-105: Admin opt-in local-dev tier with key isolation and home-dir diagnosis

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-077f

## Description

The broker SHALL support an administrator-opted-in `local-dev` mode (`--allow-local-dev`
or `rtmx broker register --local-dev`, never client-supplied) that keeps
`rtmx-runner` key isolation while permitting `0755`/`0775` host tools, stamps
signed `tier: local-dev`, rejects world-writable tools, and diagnoses `0750`/`0700`
home-directory ancestor EACCES without recommending `chmod 755 ~`.

## Acceptance Criteria

- [x] `local-dev` runs keep `RunAs` (`rtmx-runner`) isolation and stamp `tier: local-dev`
- [x] World-writable executables remain refused even in `local-dev` mode
- [x] `0750`/`0700` home ancestors report the blocked ancestor and recommend a `0755` prefix or `ci` tier (never `chmod 755 ~`)
- [x] Verified by `internal/broker/local_dev_test.go::TestLocalDevIsolatesKeyStampsTierAndDiagnosesHomePerms`
