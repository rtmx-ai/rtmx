# REQ-GO-108: Client lifecycle docs use the Go API and multi-language from-tests

## Status: NOT_STARTED
## Priority: HIGH
## Phase: 38
## External ID: rtmx-ai/REQ-MONO-086i

## Language rule

RTMX is a Go CLI. Product docs SHALL describe the Go binary, Go package layout, and Go API. Python MAY appear only as a supported user test language, PyPI CLI retirement or migration history, or the separate rtmx-sync Python server. Python SHALL NOT appear as the RTMX CLI install method, package layout, public API, or the only verification language.

## Description

`rtmx/docs/LIFECYCLE.md` SHALL update requirements through the CLI or Go API, not `from rtmx import RTMDatabase, Status`. `rtmx from-tests` SHALL be described as multi-language marker scanning. `rtmx from-pytest` MAY remain listed as the pytest results command.

## Current defect

Lifecycle uses the Python `RTMDatabase` API, says from-tests discovers pytest markers, and lists `rtmx from-pytest`.

## Files

rtmx/docs/LIFECYCLE.md

## Acceptance Criteria

- [ ] Updating Requirements does not use the Python `RTMDatabase` API.
- [ ] `from-tests` is not described as `Discover requirements from pytest markers` or `Sync from pytest markers` only.
- [ ] `from-pytest` may stay in the command list as the pytest helper.
- [ ] A docs test or inspection asserts the Go or CLI update path and multi-language from-tests wording.

## Test Cases

- rtmx/docs/language_reference_test.go — TestLifecycleDocsAreGo (GO-108)
