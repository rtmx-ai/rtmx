# Host-state migration (REQ-MONO-071k)

RTMX writes machine-global state for MCP host configs and the verification
broker. Older installs can leave a machine on a legacy state. Detect each
state without elevation, then repair it with the commands below.

Upgrade-from-previous fixtures live under:

- `internal/cmd/testdata/host-state/upgrade/mcp-unlabeled-cwd.json`
- `internal/broker/testdata/host-state/upgrade/2.0.1/fixture.json`
- `internal/broker/testdata/host-state/upgrade/2.0.3/fixture.json`

CI fails when a host-state writer changes without a fixture update
(`testdata/host-state/GATE.json`, REQ-MONO-071k).

## MCP: unlabeled absolute cwd pin

A user-global Cursor, Claude, or Codex config pins `rtmx` to one absolute
project `cwd`. Tools then answer against that project even after the user
opens another workspace.

Detect:

```bash
rtmx doctor mcp
```

The finding kind is `absolute_cwd`. Labeled `--pin` entries are intentional
and are not defects.

Repair:

```bash
rtmx doctor mcp --fix
```

The command writes a timestamped backup, removes unlabeled absolute cwd
pins, and leaves labeled pins and unrelated servers in place. Reload MCP
in Cursor, Claude, and Codex after the repair.

## Broker 2.0.1: missing verifier account and manifest

Install "succeeded" without creating the `rtmx-verify` / `rtmx-runner`
account. The daemon exits `EX_CONFIG`. The install manifest is also absent.

Detect:

```bash
rtmx broker status
```

Health is `broken`. Findings include `missing-account` and `legacy`. The
remedy is `rtmx broker repair`.

Repair:

```bash
sudo rtmx broker repair
```

One elevation converges the account, runtime directories, unit, and
manifest. The existing signing key is preserved.

## Broker 2.0.3: socket mode 0660

The verifier account exists, but the socket mode blocks the developer.

Detect:

```bash
rtmx broker status
```

Health is `broken`. The finding code is `socket`. The remedy is
`rtmx broker repair`.

Repair:

```bash
sudo rtmx broker repair
```

Repair sets the socket mode so the developer can dial, then
`rtmx broker status` reports `healthy`.

## After repair

```bash
rtmx doctor mcp
rtmx broker status
```

Both commands exit 0 on a healthy machine. Package upgrade hooks and the
first `rtmx verify` against an unhealthy broker invoke the same repair
path (REQ-MONO-071i).

## Umbrella doctor JSON (REQ-MONO-071l)

`rtmx doctor --json` prints one object with stable keys:

| Key | Meaning |
|-----|---------|
| `status` | `ok` when every section is healthy; otherwise `defects` |
| `mcp` | The same object `rtmx doctor mcp --json` prints (`status`, `findings`, `scanned`, `skipped`) |
| `broker` | `status` (`healthy`, `degraded`, or `broken`) and `findings` (`code`, `message`, `remedy`) |

The command exits non-zero when `status` is `defects`.
