# Cross-repository requirement links

Community `rtmx move` and `rtmx clone` transfer or fork a requirement between
two local rtmx checkouts. Those commands stay ungated. Team or Enterprise
entitlement is not required for local checkouts.

## Two-repo happy path

Register the second checkout as a remote, then clone or move:

```bash
# From the system repository
rtmx remote add firmware --repo example/firmware --path ../firmware

rtmx clone REQ-SYS-010 --to firmware
# or: rtmx clone REQ-SYS-010 --to ../firmware
# or: rtmx move REQ-SYS-010 --to firmware
```

When a Sync alias is configured, provenance uses the resolvable form
`sync:ALIAS:REQ-ID` (for example `sync:firmware:REQ-SYS-010`). That link is
stored on `dependencies` so `sync:ALIAS:REQ-ID` shadow resolution can find it.
An existing PM `external_id` (Jira, Asana, and similar) is preserved. An
existing `alm_object_id` is copied with the requirement row.

Without a registered alias, Community local checkouts still work: `--to` may
name the other checkout path, and provenance falls back to
`{directory}/{REQ-ID}`.

## Fail closed

An unauthorized target exits non-zero and writes neither database. That
includes an unknown alias, a registered remote with no local path, a path
that is not rtmx-enabled, and (when remotes are configured) a checkout that
is not one of those registered remotes.

## Health rollup

Local `rtmx health` stays available on Community (entitlement-v1
`never_gates`). `rtmx health --rollup` aggregates immediate linked
repositories. A child that is unauthorized or unreachable is named in the
output and the command exits non-zero. Traversal stops at depth 1.
`--rollup` requires Team or Enterprise (`RTMX_ENTITLEMENT=team` or
`enterprise`).
