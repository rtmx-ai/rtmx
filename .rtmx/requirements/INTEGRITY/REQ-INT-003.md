# REQ-INT-003: Git Branch Protection Integration

## Metadata
- **Category**: INTEGRITY
- **Subcategory**: Centralized
- **Priority**: MEDIUM
- **Phase**: 17
- **Status**: COMPLETE
- **Dependencies**: REQ-INT-001

## Requirement

RTMX shall provide tooling and documentation for enforcing database integrity via Git branch protection. CI shall gate merges with test and lint, stay read-only, and shall not auto-commit RTM status to the protected branch.

## Rationale

Protected main requires signed commits. CI therefore cannot push status updates. Branch protection plus `rtmx security` audits remain the enforcement path.

## Acceptance Criteria

1. CI does not contain a `verify-requirements` auto-commit job.
2. CI keeps Test and Lint jobs.
3. CI does not stage or commit RTM database updates.
4. CI does not run `rtmx verify --update`.
5. `rtmx security` checks branch protection via the GitHub API.
6. CI permissions stay `contents: read`.

## Test Strategy

- `test/branch_protection_test.go` inspects CI and `rtmx security`.
- `rtmx security` reports branch protection posture.
