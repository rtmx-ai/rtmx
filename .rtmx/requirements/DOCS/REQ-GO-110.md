# REQ-GO-110: Client CLAUDE.md describes the Go implementation as the product

## Status: NOT_STARTED
## Priority: HIGH
## Phase: 38
## External ID: rtmx-ai/REQ-MONO-086k

## Language rule

RTMX is a Go CLI. Product docs SHALL describe the Go binary, Go package layout, and Go API. Python MAY appear only as a supported user test language, PyPI CLI retirement or migration history, or the separate rtmx-sync Python server. Python SHALL NOT appear as the RTMX CLI install method, package layout, public API, or the only verification language.

## Description

`rtmx/CLAUDE.md` SHALL describe the Go CLI as the RTMX product. It SHALL NOT present the repository as a current port of the Python CLI. Python parity commands, `python -m rtmx`, and output/config matching MAY remain only when labeled historical.

## Current defect

CLAUDE.md says the Go CLI is a port of the Python CLI, requires `make parity` and `python -m rtmx status`, and requires output/config/CSV/JSON to match Python. Project structure already describes the Go layout.

## Files

rtmx/CLAUDE.md

## Acceptance Criteria

- [ ] Overview states the Go implementation is the product, not a current Python port.
- [ ] `make parity` and `python -m rtmx status` are removed or labeled historical.
- [ ] Compatibility requirements do not require matching a living Python CLI unless labeled historical.
- [ ] A docs test or inspection asserts the overview and parity wording.

## Test Cases

- rtmx/docs/language_reference_test.go — TestClaudeMdDescribesGoProduct (GO-110)
