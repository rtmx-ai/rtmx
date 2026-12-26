# REQ-CI-001: Closed-Loop Verification in CI

## Metadata
- **Category**: CI
- **Subcategory**: Verify
- **Priority**: P0
- **Phase**: 14
- **Status**: COMPLETE
- **Dependencies**: REQ-GO-018
- **Blocks**: REQ-GO-047

## Requirement

CI pipeline shall run the Go test suite on main and pull requests. It shall not auto-commit RTM status: main requires signed commits, and status changes land through signed developer commits.

## Rationale

The earlier `verify-requirements` job ran `rtmx verify --update` and pushed unsigned status commits. That path cannot land on protected main. Closed-loop verification stays on the developer machine (`rtmx verify --update`) and in signed pull requests.

## Acceptance Criteria

1. CI runs `go test` on main pushes and pull requests.
2. CI does not contain a `verify-requirements` auto-commit job.
3. CI does not run `rtmx verify --update`.
4. CI does not push RTM status commits.
5. Pipeline status visible in GitHub Actions.

## Files to Create/Modify

- `.github/workflows/ci.yml`
- `test/ci_test.go`
