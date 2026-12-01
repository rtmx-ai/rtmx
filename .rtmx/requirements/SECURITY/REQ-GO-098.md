# REQ-GO-098: Broker owns zero machine-level language toolchains

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-076e

## Description

The verification broker SHALL remain a thin, language-agnostic isolation and
signing kernel that owns no machine-level language toolchains. `rtmx broker
provision-python` is withdrawn and registering a Python project without a
command asks for the repository's own test command after `--` without pointing
users at an untracked working-tree `.venv`.

## Acceptance Criteria

- [x] `rtmx broker provision-python` subcommand does not exist
- [x] Python project auto-detection does not pick a machine-level interpreter
- [x] Register error asks for the repository's own command after `--` and does not suggest `<repo-venv>`
- [x] Verified by `internal/cmd/broker_python_test.go::TestBrokerHasNoMachineToolchainCommand`
