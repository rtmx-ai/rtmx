# REQ-GO-103: Legacy v0/v1 tier ranking and pre-076 daemon key rotation

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-077l

## Description

Pre-v2 (v0/v1) attestations SHALL rank as tier `legacy` strictly below every v2
tier and SHALL NOT satisfy default `required` mode unless explicitly allowed by
administrator policy. `rtmx broker rotate-key` SHALL rotate the daemon signing
key and record the previous public key as `revoked` in the machine policy file.

## Acceptance Criteria

- [x] v0/v1 records verify cryptographically as `legacy` in advisory mode
- [x] Default `required` mode rejects `legacy` with `legacy_tier`
- [x] `rtmx broker rotate-key` rotates the key and marks the prior key `revoked`
- [x] Verified by `internal/broker/legacy_tier_test.go::TestLegacyRecordsRankBelowAllTiersAndPre076KeyRotates`
