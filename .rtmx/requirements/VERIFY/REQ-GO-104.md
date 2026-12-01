# REQ-GO-104: Anti-downgrade accepted_tiers policy and key-scoped expectedCommand

## Status: COMPLETE
## Priority: P0
## Phase: 20
## External ID: rtmx-ai/REQ-MONO-077e

## Description

`accepted_tiers` policy SHALL be loaded from root-owned machine policy (validated
against `TrustPolicy` / permissions) or signed org policy. Repository config
(`rtmx.yaml`) and CLI flags MAY tighten but SHALL NEVER loosen `accepted_tiers`.
`Evaluator` SHALL scope local `expectedCommand` cross-checking to local keys, and
`rtmx status` SHALL report attested counts broken down by tier.

## Acceptance Criteria

- [x] Repo `rtmx.yaml` attempting to add `local-dev` or `legacy` emits a warning and does not grant `COMPLETE`
- [x] Developer-writable machine policy file is refused with `untrusted_policy`
- [x] Authorized CI/org keys verify cleanly even when local registry command differs
- [x] `rtmx status` and `rtmx status --json` report per-tier attested counts
- [x] Verified by `internal/broker/tier_policy_test.go::TestPolicyCannotBeLoosenedAndExpectedCommandIsKeyScoped`
