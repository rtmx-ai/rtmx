# Reference migration (REQ-MONO-072h)

Existing RTM databases can keep COMPLETE rows whose `test_module` or
`test_function` no longer resolve. Readers treat those rows as stale.
Migrate them with `rtmx audit refs --fix`. The command never deletes rows.

## Detect

```bash
rtmx audit refs
rtmx health
```

`rtmx audit refs` exits 1 when any COMPLETE requirement references a file
or function that does not exist. `rtmx health` reports the same rows as a
blocking `test_references` failure.

In-progress rows with missing tests are listed and do not change the audit
exit code.

## Repair

Review the plan, then apply it:

```bash
rtmx audit refs --fix
rtmx audit refs --fix --yes
```

Without `--yes`, the command prints the plan and waits for confirmation.
`--dry-run` prints the plan and writes nothing.

The fixer:

- rebinds a row when a requirement marker names an existing test
- relocates a row when the named function exists in exactly one other file
- demotes a COMPLETE row with no discoverable test to PARTIAL and writes
  the provenance tag `stale_test_reference`
- leaves in-progress rows with no discoverable test for human action

## Backup and idempotence

Before any change, the command writes the pre-fix database under
`.rtmx/backups/`. A second `--fix` run is a no-op and does not write
another backup.

## After the repair

```bash
rtmx health
```

`test_references` no longer fails on stale COMPLETE rows. Remaining
warnings name only the demoted or in-progress rows that still need a
human decision. Bind a real test, then run `rtmx verify` to promote a
row after that test passes.
