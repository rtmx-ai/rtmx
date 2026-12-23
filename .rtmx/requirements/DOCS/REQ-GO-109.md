# REQ-GO-109: Client patterns docs install the Go binary

## Status: NOT_STARTED
## Priority: HIGH
## Phase: 38
## External ID: rtmx-ai/REQ-MONO-086j

## Language rule

RTMX is a Go CLI. Product docs SHALL describe the Go binary, Go package layout, and Go API. Python MAY appear only as a supported user test language, PyPI CLI retirement or migration history, or the separate rtmx-sync Python server. Python SHALL NOT appear as the RTMX CLI install method, package layout, public API, or the only verification language.

## Description

`rtmx/docs/patterns.md` SHALL install RTMX as the Go binary in CI examples and SHALL NOT use `pip install rtmx` or the Python `RTMDatabase` API as the product API. Pytest markers MAY remain one example if verify is not described as pytest-only.

## Current defect

Client patterns still say `pip install rtmx`, `RTMDatabase.load`, and verify runs `@pytest.mark.req()` tests.

## Files

rtmx/docs/patterns.md

## Acceptance Criteria

- [ ] CI install step uses the Go binary, not `pip install rtmx`.
- [ ] Agent anti-pattern does not call `RTMDatabase.load`.
- [ ] Verify description is multi-language or points at the markers guide.
- [ ] A docs test or inspection asserts those strings.

## Test Cases

- rtmx/docs/language_reference_test.go — TestPatternsDocsAreGo (GO-109)
