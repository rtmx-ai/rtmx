# REQ-CI-004: Screenshot Generation

## Metadata
- **Category**: CI
- **Subcategory**: Docs
- **Priority**: MEDIUM
- **Phase**: 14
- **Status**: COMPLETE
- **Dependencies**: REQ-GO-010, REQ-GO-011, REQ-GO-012

## Requirement

CI shall keep a smoke-test job that runs key CLI commands. It shall not run a screenshots job that writes CLI text dumps named screenshots or auto-opens documentation PRs.

## Rationale

The previous screenshots job wrote text dumps and uploaded a `terminal-screenshots` artifact. That job did not produce the launch GIFs or PNG assets used in README and docs. Smoke-test already exercises `rtmx status`, `rtmx backlog`, and `rtmx health`.

## Acceptance Criteria

1. CI does not include a `screenshots` job.
2. CI does not upload a `terminal-screenshots` artifact.
3. CI keeps the `smoke-test` job for CLI output coverage.

## Files to Create/Modify

- `.github/workflows/ci.yml`
- `test/ci_screenshots_test.go`
