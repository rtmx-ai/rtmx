# REQ-GO-096: Ephemeral per-run state isolation

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-076c

## Description

Each broker verification run SHALL execute inside a fresh, mode-`0700` per-run
`runSpace` with isolated `HOME`, `TMPDIR`, `XDG_*`, and build caches, serialized
across runs and removed on exit so repository runs cannot leak state across
verifications.

## Acceptance Criteria

- [x] Every run starts with empty `HOME`, `TMPDIR`, and `GOCACHE`
- [x] Per-run state directories are removed on both passing and failing runs
- [x] Verified by `internal/broker/run_state_test.go::TestEachRunStartsWithEmptyStateAndLeavesNone`
