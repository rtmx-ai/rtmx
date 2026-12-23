# REQ-GO-113: Example template and audit report are historical or Go

## Status: NOT_STARTED
## Priority: MEDIUM
## Phase: 38
## External ID: rtmx-ai/REQ-MONO-086n

## Language rule

RTMX is a Go CLI. Product docs SHALL describe the Go binary, Go package layout, and Go API. Python MAY appear only as a supported user test language, PyPI CLI retirement or migration history, or the separate rtmx-sync Python server. Python SHALL NOT appear as the RTMX CLI install method, package layout, public API, or the only verification language.

## Description

`rtmx/templates/example.typ` and `rtmx/AUDIT_REPORT.md` SHALL be labeled historical or rewritten to the Go API. The template SHALL NOT present `from rtmx import RTMDatabase` as the current product API. The audit report SHALL NOT read as the current product status of a living Python CLI.

## Current defect

example.typ shows `from rtmx import RTMDatabase`. AUDIT_REPORT.md is a 2026-02-11 Go-port parity audit against the Python CLI.

## Files

rtmx/templates/example.typ; rtmx/AUDIT_REPORT.md

## Acceptance Criteria

- [ ] example.typ uses the Go API or is labeled a historical Python-era sample.
- [ ] AUDIT_REPORT.md is labeled a historical 2026-02-11 Go-port parity audit, or is rewritten so it does not treat the Python CLI as current.
- [ ] A docs test or inspection asserts the label or Go rewrite.

## Test Cases

- rtmx/docs/language_reference_test.go — TestTemplateAndAuditAreHistoricalOrGo (GO-113)
