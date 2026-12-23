# REQ-GO-111: Client API docs retire the Python pdoc

## Status: NOT_STARTED
## Priority: MEDIUM
## Phase: 38
## External ID: rtmx-ai/REQ-MONO-086l

## Language rule

RTMX is a Go CLI. Product docs SHALL describe the Go binary, Go package layout, and Go API. Python MAY appear only as a supported user test language, PyPI CLI retirement or migration history, or the separate rtmx-sync Python server. Python SHALL NOT appear as the RTMX CLI install method, package layout, public API, or the only verification language.

## Description

`rtmx/docs/api/` SHALL NOT remain generated pdoc for the old Python package. It SHALL be removed or replaced with Go API docs for `pkg/rtmx` and the supported public packages. GitHub Pages 404 for `/docs/api/` is unpublished hosting, not a substitute for retiring the pdoc tree.

## Current defect

`docs/api/rtmx.html` is pdoc 16.0.0 for the Python package, including `RTMDatabase`. Not linked from README. GitHub Pages `/docs/api/` returns 404.

## Files

rtmx/docs/api/

## Acceptance Criteria

- [ ] `docs/api/rtmx.html` is not pdoc Python package documentation, or the tree is removed.
- [ ] If API docs remain, they describe the Go API.
- [ ] README and site docs still do not link a Python package API.
- [ ] A docs test or inspection asserts pdoc/Python package markers are gone.

## Test Cases

- rtmx/docs/language_reference_test.go — TestApiDocsAreNotPythonPdoc (GO-111)
