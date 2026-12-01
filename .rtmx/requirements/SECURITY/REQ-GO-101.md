# REQ-GO-101: Attestation schema v2 with signed tier, key_id, and typed environment_digest

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-077d

## Description

`rtmx` SHALL sign and verify `rtmx.attestation/v2` records carrying mandatory
signed `tier`, `key_id`, and sorted typed `environment_digest` entries while
preserving v0/v1 readability as `legacy` and rejecting unknown future schemas
with `ErrUnsupportedSchema`.

## Acceptance Criteria

- [x] Conforms to `verification-attestation-v2.json` and shared v2 fixtures
- [x] Tampering with `tier`, `key_id`, or `environment_digest` invalidates signature
- [x] `VerifyV1Only` confirms 2.1.x readers reject v2 with `ErrUnsupportedSchema`
- [x] Verified by `internal/attestation/schema_v2_test.go::TestAttestationV2SignsTierKeyIDAndTypedDigests`
