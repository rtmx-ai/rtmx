# rtmx audit refs (REQ-MONO-072f)

`rtmx audit refs` resolves every `test_module` and `test_function` against the
project files. It does not execute tests and does not use the network.

## Exit codes

- Exit code 0: no COMPLETE requirement has an unresolved reference.
- Exit code 1: at least one COMPLETE requirement references a file or function
  that does not exist.

In-progress rows with missing tests are reported and do not change the exit
code.

## JSON

`rtmx audit refs --json` prints one object with stable keys:

| Key | Meaning |
|-----|---------|
| `summary` | Counts for `declared`, `resolved`, `planned`, `file_missing`, `function_missing`, and `unknown` |
| `blocking` | Requirement IDs that make the command exit 1 |
| `findings` | Per-row results with `req_id` and `class` |

## CI

```bash
rtmx audit refs
```

`rtmx init` and `rtmx bootstrap agents` print this command as a pre-commit or
CI step.

Repair stale references with the migration steps in
[REFERENCE_MIGRATION.md](REFERENCE_MIGRATION.md).
