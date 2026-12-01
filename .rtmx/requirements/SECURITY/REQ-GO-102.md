# REQ-GO-102: Trust-root keyring with per-key tier ceiling and revocation

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-077k

## Description

`rtmx` SHALL evaluate v2 attestations against an administrator- or organization-
controlled trust-root keyring mapping each `key_id` to its public key,
`max_tier`, `status` (`active`/`revoked`), and `scope` (`local`/`org`/`ci`),
refusing records whose claimed tier exceeds the key ceiling or whose key is
revoked or unknown.

## Acceptance Criteria

- [x] Local daemon key claiming `tier: ci` is rejected with `tier_exceeds_key_ceiling`
- [x] Revoked and unknown keys are rejected with `key_revoked` / `unknown_key`
- [x] Supports both machine policy files and in-memory signed org policy
- [x] Verified by `internal/broker/keyring_test.go::TestKeyringEnforcesPerKeyTierCeilingAndRevocation`
