# REQ-GO-106: Client schema is language-neutral with Go API examples

## Status: NOT_STARTED
## Priority: HIGH
## Phase: 38
## External ID: rtmx-ai/REQ-MONO-086g

## Language rule

RTMX is a Go CLI. Product docs SHALL describe the Go binary, Go package layout, and Go API. Python MAY appear only as a supported user test language, PyPI CLI retirement or migration history, or the separate rtmx-sync Python server. Python SHALL NOT appear as the RTMX CLI install method, package layout, public API, or the only verification language.

## Description

`rtmx/docs/schema.md` SHALL describe `test_module` as a test file path, not a Python test file path. Programmatic examples SHALL use the Go API (`database.Load` or equivalent) rather than `from rtmx import RTMDatabase` or `from rtmx.schema import`.

## Current defect

`test_module` is `Python test file path`; examples use `from rtmx import RTMDatabase` and `from rtmx.schema import`. Site schema already says `Test file path`.

## Files

rtmx/docs/schema.md

## Acceptance Criteria

- [ ] `test_module` description is language-neutral, matching the site schema page.
- [ ] Custom-extension and API examples use the Go API or CLI, not `from rtmx import RTMDatabase`.
- [ ] A docs test or inspection asserts those strings.

## Test Cases

- rtmx/docs/language_reference_test.go — TestSchemaDocsAreGo (GO-106)
