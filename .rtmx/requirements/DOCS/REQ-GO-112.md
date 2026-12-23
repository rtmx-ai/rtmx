# REQ-GO-112: Python-era ADRs are superseded

## Status: NOT_STARTED
## Priority: MEDIUM
## Phase: 38
## External ID: rtmx-ai/REQ-MONO-086m

## Language rule

RTMX is a Go CLI. Product docs SHALL describe the Go binary, Go package layout, and Go API. Python MAY appear only as a supported user test language, PyPI CLI retirement or migration history, or the separate rtmx-sync Python server. Python SHALL NOT appear as the RTMX CLI install method, package layout, public API, or the only verification language.

## Description

Python-era ADRs `0002-click-cli-framework.md`, `0003-lazy-imports.md`, `0004-pytest-markers-traceability.md`, `0005-adapter-pattern.md`, and `ADR-006-npm-distribution.md` SHALL be marked superseded or historical. ADR-006 SHALL NOT describe PyPI as the current distribution method. Current CLI framework is Cobra; current distribution is the Go binary.

## Current defect

ADR-0002 and ADR-0003 are Accepted for Click and lazy Python imports. ADR-006 is Rejected but still says RTMX is currently distributed exclusively via PyPI. ADR-0004 and ADR-0005 remain Accepted Python-era decisions.

## Files

rtmx/docs/adr/0002-click-cli-framework.md; 0003-lazy-imports.md; 0004-pytest-markers-traceability.md; 0005-adapter-pattern.md; ADR-006-npm-distribution.md

## Acceptance Criteria

- [ ] Each listed ADR is marked Superseded or Historical, not Accepted as current product design.
- [ ] ADR-006 context does not state that RTMX is currently distributed exclusively via PyPI.
- [ ] A docs test or inspection asserts status and ADR-006 distribution wording.

## Test Cases

- rtmx/docs/language_reference_test.go — TestPythonEraAdrsSuperseded (GO-112)
