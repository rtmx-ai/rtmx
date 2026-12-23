# REQ-GO-107: Client configuration docs use Go config access

## Status: NOT_STARTED
## Priority: HIGH
## Phase: 38
## External ID: rtmx-ai/REQ-MONO-086h

## Language rule

RTMX is a Go CLI. Product docs SHALL describe the Go binary, Go package layout, and Go API. Python MAY appear only as a supported user test language, PyPI CLI retirement or migration history, or the separate rtmx-sync Python server. Python SHALL NOT appear as the RTMX CLI install method, package layout, public API, or the only verification language.

## Description

`rtmx/docs/configuration.md` programmatic access SHALL use the Go config loader (`config.Load` / `config.LoadFromDir` or equivalent). It SHALL NOT use `from rtmx import RTMXConfig, load_config`. Pytest keys MAY remain as one language integration.

## Current defect

Programmatic Access still shows `from rtmx import RTMXConfig, load_config`.

## Files

rtmx/docs/configuration.md

## Acceptance Criteria

- [ ] Programmatic Access section uses the Go config API or CLI.
- [ ] The page does not import `RTMXConfig` or `load_config` from the Python package.
- [ ] A docs test or inspection asserts the Go example.

## Test Cases

- rtmx/docs/language_reference_test.go — TestConfigurationDocsAreGo (GO-107)
