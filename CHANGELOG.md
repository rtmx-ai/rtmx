# Changelog

All notable changes to RTMX are documented in this file.
Format follows [Keep a Changelog](https://keepachangelog.com/).

## [Unreleased]

### Changed

- Benchmark config parsing in `run-benchmark.sh` uses the Go `yaml.v3`
  helper `bench-config` instead of grep/awk/sed. Nested keys, including
  three levels, and all 23 language configs match the Go parser
  (REQ-BENCH-012).
- The next major release will default `verify.attestation` to `required`.
  This minor release keeps the default `advisory` so `rtmx status` and
  `rtmx health` continue to report the unattested COMPLETE count. Projects
  that need the current behavior after the major release can set
  `verify.attestation: advisory` explicitly (REQ-MONO-072j).

### Added

- MCP `health` returns additive `project_root`, `db_path`, and `binding_source`
  (`flag`, `env`, `roots`, `ancestor`). Startup stderr names the same fields
  (REQ-MONO-071b). Marketplace pack minor bumped for the additive output.
- Package post-install hooks and `rtmx verify` repair an unreachable or
  unhealthy broker with at most one elevation. A healthy broker never prompts.
  Elevate failure names `rtmx broker repair` (REQ-MONO-071i).
- Release gate for host-state writers: upgrade fixtures for unlabeled MCP
  cwd pins and broker 2.0.1/2.0.3, CI fails a writer change without a fixture
  update, and `docs/HOST_STATE_MIGRATION.md` lists detect and repair commands
  (REQ-MONO-071k).
- `rtmx health` reports attested counts per tier on the attestation check
  (`attested tiers: local-isolated=1`). Required mode still honors named
  `verify.accepted_tiers` (REQ-MONO-074d).
- First-class `parent_id` and `allocation_level` columns, the `alm` schema,
  and net-new `rtmx tree` / `rtmx trace --upstream|--downstream` commands walk
  SPEC-HIERARCHY allocation without using Child Requirements dependencies
  (REQ-MONO-078d). Cycles and multi-parent reuse fail closed.

## [2.2.0] - 2026-12-01

### Added

- Attestation schema v2 (`rtmx.attestation/v2`, `REQ-GO-101` / `REQ-MONO-077d`):
  the verification broker now signs `tier` (`ci`, `local-container`,
  `local-isolated`, `local-dev`), `key_id`, and sorted typed `environment_digest`
  entries (`argv`, `env`, `tool`, `policy`, `lockfile`, `image`, `broker`).
  Older 2.1.x readers reject v2 cleanly as `unsupported_schema`.
- Trust-root keyring and machine policy (`/etc/rtmx/policy.json`,
  `rtmx.keyring/v1`, `REQ-GO-102` / `REQ-MONO-077k`): binds each `key_id` to
  its Ed25519 public key, maximum authorized tier ceiling, active/revoked status,
  and scope (`local`, `org`, `ci`). Refuses tier spoofing (`tier_exceeds_key_ceiling`),
  revoked keys (`key_revoked`), and developer-writable policy files (`untrusted_policy`).
- `rtmx broker rotate-key` (`REQ-GO-103` / `REQ-MONO-077l`): rotates the daemon
  signing key and marks the previous public key `revoked` in the machine policy
  file. Pre-v2 (v0/v1) attestations now rank as tier `legacy` strictly below all
  v2 tiers and are excluded from default `verify.attestation: required` mode.
- Anti-downgrade `accepted_tiers` evaluation and key-scoped command cross-check
  (`REQ-GO-104` / `REQ-MONO-077e`): repo `rtmx.yaml` (`verify.accepted_tiers`)
  may tighten accepted tiers but can never loosen past administrator policy
  (emitting a warning instead). Local `expectedCommand` cross-checking applies
  only to local keys so CI/org attestations verify cleanly on laptops with
  different local commands. `rtmx status` and `rtmx status --json` now report
  attested counts broken down by tier (`by_tier`).
- Administrator opt-in `local-dev` execution tier (`--allow-local-dev` on the
  daemon or `rtmx broker register --local-dev`, `REQ-GO-105` / `REQ-MONO-077f`):
  preserves `rtmx-runner` key isolation while permitting `0755`/`0775` host
  tools (such as Homebrew), stamps signed `tier: local-dev`, rejects
  world-writable executables, and diagnoses inaccessible `0750`/`0700` home
  directories without recommending `chmod 755 ~`.

## [2.1.3] - 2026-12-01

### Removed

- `rtmx broker provision-python` (added in 2.1.1) is withdrawn. The broker no longer
  installs or chooses a language interpreter; a repository provides its own toolchain
  and dependencies, and registers its own test command. Registering a Python project
  without a command now asks for the repository's command after `--` without pointing
  users at an untracked working-tree `.venv`.

### Security

- Strict runner `PATH` and environment hardening (`REQ-GO-099` / `REQ-MONO-077a`):
  when `TrustPolicy` is active, `runnerEnv` filters untrusted directories out of
  `PATH`, refuses `PATH`, `LD_*`, `DYLD_*`, `DEVELOPER_DIR`, and `GOTOOLCHAIN`
  overrides in `runner.Env`, rejects relative `argv[0]` values or symlinks escaping
  the per-run snapshot, validates `#!` shebang interpreters (including `/usr/bin/env`),
  and verifies the backing binary behind macOS `/usr/bin` Xcode shims.
- Broker execution bounds and runner containment (`REQ-GO-100` / `REQ-MONO-077b`):
  enforces daemon-configured run timeout (`--run-timeout`, default 10m), combined
  stdout/stderr byte cap (`--max-output-bytes`, default 16 MiB), per-run snapshot
  disk and entry-count quotas (`--max-runspace-bytes`, `--max-runspace-files`), and
  process-group plus UID-wide `rtmx-runner` cleanup on every exit, failing closed
  without signing an attestation on any breach.
- Added cross-project broker CLI traceability (`REQ-GO-095` through `REQ-GO-100`)
  linked to `REQ-MONO-076b..e` and `REQ-MONO-077a..b`.

## [2.1.2] - 2026-11-30

### Fixed

- On macOS the verification daemon now installs to `/opt/rtmx/libexec/verify`
  instead of `/usr/local/libexec/rtmx/verify`. `/usr/local` is Homebrew's prefix on
  Intel Macs, and the installer created `/usr/local/libexec` owned by root, after
  which `brew upgrade` refused to run ("directories not writable by your user") and
  the post-install hook could not enable the broker. `rtmx broker upgrade` moves an
  existing install: it starts the service from the new path, then removes the old
  binary and the directories the installer created if they are empty.

### Upgrade notes

- Upgrading from 2.1.0 or 2.1.1 needs one manual step, because brew checks the
  directory before it can run the new post-install hook:
  `sudo chown "$USER" /usr/local/libexec && brew upgrade rtmx && sudo rtmx broker upgrade`.
  After that `/usr/local/libexec` is removed (or left to Homebrew) and later upgrades
  need no workaround.

## [2.1.1] - 2026-11-30

### Added

- `rtmx broker provision-python` installs a root-owned, relocatable Python and a
  hash-locked package set at `/opt/rtmx/toolchain/python` so Python projects can be
  verified (REQ-MONO-076e). The daemon refuses a Python found on a developer PATH, which
  until now left Python projects unverifiable. Only exact, hashed pins are accepted,
  wheels only; a framework or Homebrew Python is refused because a copy still loads its
  standard library from the original, developer-writable location.
- `rtmx broker register` detects pytest projects and registers the provisioned
  interpreter (`python3 -m pytest -q`); without the toolchain it names the step to run.

## [2.1.0] - 2026-11-29

### Known issues

- **The broker isolation design has had no independent human review (REQ-MONO-076).**
  It was shipped on the project owner's decision after a self-review
  (`system/features/broker-registration/SECURITY-REVIEW.md`) and a proof against the
  installed daemon. Daemons from before 2.1.0 run repository test code as the account
  that owns the signing key, so code under test can read the key; `rtmx broker status`
  warns about them and `sudo rtmx broker upgrade` replaces them. Windows is not
  covered (the daemon there needs `--unsafe-same-user-runner`).

### Upgrade notes

- Run `sudo rtmx broker upgrade` after installing 2.1.0. It creates the `rtmx-runner`
  account, takes ownership of the key and runtime directories for root, rewrites the
  service unit (the daemon now runs as root and drops to the runner for repository
  code), and copies the detected Go installation to `/opt/rtmx/toolchain/go`.
- The daemon refuses developer-writable tools. Registry entries written by older
  versions that name a tool under a user-owned prefix (for example
  `/usr/local/bin/go` on Intel Homebrew) or that rely on `HOME` or cache paths under
  `/var/lib/rtmx` stop working; re-register them (`rtmx broker register --subdir <dir>`
  or `--workspace`), or delete the entry and let the default-runner catalog match.
- Only Go has a provisioned, root-owned toolchain. Python and Node projects cannot be
  verified through the isolated daemon until their toolchains are provisioned the
  same way.
- `rtmx broker register` for a monorepo no longer overwrites other projects: entries
  are per project directory (REQ-MONO-073c).

### Added

- **Runner isolation (REQ-MONO-076, in progress)**
  - The daemon now runs as root, owns the signing key, and executes everything
    repository-controlled (unpacking the submitted snapshot, then the test command)
    as an unprivileged runner account (`--runner-user`, default `rtmx-runner`) with no
    supplementary groups. Test code can no longer read the signing key.
  - The daemon refuses to start without a runner account unless
    `--unsafe-same-user-runner` is passed; the unsafe configuration is never the
    default. `rtmx broker status` shows `isolation` and warns when a daemon does not
    isolate test code (including daemons that predate the field).
  - Each run gets its own state (snapshot, HOME, caches, temp), removed afterwards;
    runs are serialized. The shared `work/.runner` directory is gone.
  - The daemon executes only tools it can trust: the file, every ancestor, and every
    symlink must be root-owned and not group- or world-writable; a developer-writable
    PATH entry is skipped, not trusted. Registry and catalog paths get the same check.
    `rtmx broker install` copies the detected Go installation to a root-owned
    `/opt/rtmx/toolchain/go` (`--go-root` to choose).
  - Installing or upgrading takes ownership of the key and runtime directories for
    root and creates the runner account. Cold per-run caches make runs slower than
    the shared cache did.
  - Not covered: Windows (requires the explicit opt-out); concurrency (one run at a
    time); a human review of this design is still required before release.

- **Versioned broker protocol and records (REQ-MONO-075)**
  - The broker socket protocol is versioned: requests and responses carry an
    integer `v`, a missing `v` is v0 (today's behavior, unchanged), and the
    daemon answers a version it does not list with `unsupported_version` plus
    its supported list. The client retries once at the highest shared version,
    or fails naming both lists. Malformed or wrong-typed requests are refused
    with `bad_request` and never stop the daemon.
  - `system/contracts/broker-wire-v1.json` defines the wire shape; the client's
    real request bytes and the daemon's real response bytes are validated
    against it, with field sets compared in both directions.
  - New attestation records carry `schema: rtmx.attestation/v1` inside the
    signed payload. Existing records verify unchanged as v0; adding, stripping,
    or editing the marker invalidates the signature; an unknown newer schema is
    refused (`unsupported_schema`). The evaluator reports each record's schema
    version.
  - Registry and catalog entries carry a schema marker (`rtmx.registry/v1`,
    `rtmx.catalog/v1`). Entries without one load unchanged as v0; an entry from a
    newer schema is refused with the daemon version and the upgrade remedy.
  - The daemon answers a `hello` request with its build version, supported wire
    versions, and mode. `rtmx broker status` shows them (no elevation); `rtmx
    verify` and `rtmx broker install` warn when the daemon is older or newer and
    name `rtmx broker upgrade` (new alias: `rtmx broker repair`). The release
    stamps the daemon's version at link time.
  - Release gate: fixtures captured from the real 2.0.4 daemon (request,
    response, signed record) and from pre-marker registry and catalog entries
    must keep working, and the bytes every current writer produces are pinned, so
    changing a wire message, record, or entry writer fails the build until the
    change is acknowledged and the outgoing release is captured
    (`scripts/capture-upgrade-fixtures.py`).
  - Records written by this version carry the new signed field; an rtmx older
    than 2.1 cannot verify them (it reports a bad signature). Upgrade readers
    before re-attesting. Records already committed keep working everywhere.

- **Broker registration without a prompt per repository (REQ-MONO-073)**
  - The broker resolves a project's command from the admin-owned registry, then
    from an admin-owned default-runner catalog (`/etc/rtmx/catalog.d`, installed
    with the broker; Go first), else fails closed. The repository can influence
    only *which* fixed entry matches (by files that exist), never the argv or
    environment, so REQ-MONO-071j holds. `verify --registry-only` turns the
    catalog off for fleets that want strict pinning.
  - Registry entries and attestations carry a project directory, so one
    repository identity can hold several projects (a monorepo). Entries without a
    directory still mean the repository root.
  - `rtmx broker register --subdir <dir>` and `--workspace` (plan printed first,
    one elevation for every `rtmx.workspace.projects` entry; undetectable
    projects are listed, not guessed). Registering from inside a subdirectory
    scopes the entry to it.
  - The runner environment is built by the broker (PATH, HOME and caches under
    `<workdir>/.runner`); nothing from the client reaches it, and no `sh -c`
    wrapper is needed.
  - `rtmx broker status` reports, without elevation, whether the current project
    resolves through a registry entry, a catalog entry, or nothing.
  - The evaluator cross-checks the attested command and project directory
    against the registry entry, else the catalog entry (`wrong_project` reason).
- **Contract conformance gate (REQ-MONO-075d)** — `verification-attestation-v1.json`
  now lists `repo_id` and `project_dir`. A strict test validates real emitted and
  committed records against the published schema, compares field sets in both
  directions, and fails on drift either way.

- **Verifier attestations are enforced, not just signed (REQ-MONO-072i)** — in
  2.0.x the broker could not verify any project (its work directory was never
  populated, no public key was published) and `rtmx verify --update` wrote
  COMPLETE without it. 2.1 wires the moat into the shipped binaries:
  - `rtmx verify --update` obtains a broker attestation for each newly COMPLETE
    requirement (one test run, one signature per requirement) and stores it in
    `<rtm dir>/attestations/`. The broker receives the committed snapshot as a
    git pack, so no file access is shared with the developer account. Uncommitted
    changes to tracked files block attestation.
  - `rtmx verify --attest` back-fills attestations for existing COMPLETE rows
    (migration from 2.0.x).
  - `rtmx broker register [-- command]` records a repository (identified by its
    root commit) and the test command the broker runs, in the administrator-owned
    registry. The broker never executes a command taken from the repository.
  - `rtmx broker status` reports reachability, public key and registration.
  - The daemon publishes its public key at startup (`verify.pub`), which fixes
    existing installs on the next reload.
  - `verify.attestation: advisory | required` in `rtmx.yaml`. Default `advisory`
    (2.1): nothing is hidden, `status`/`health` report how many COMPLETE rows
    have no valid attestation and why. `required`: unattested COMPLETE rows count
    as PARTIAL in `status`, `health` and MCP reads. In both modes `verify --results`
    writes COMPLETE only for requirements it could attest; in `required` mode the
    MCP `verify` tool never writes COMPLETE.
  - `RTMX_VERIFIER_PUBKEY`, `RTMX_VERIFIER_REGISTRY`, `RTMX_VERIFIER_SOCKET`
    override locations (CI machines need only the public key).
  - `rtmx health` resolves test references instead of counting strings
    (REQ-MONO-072a/b). New `test_references` check: a COMPLETE row whose
    `test_module` does not exist or whose `test_function` is not defined is a
    blocking failure; in-progress rows warn; rows for not-yet-built work are
    reported as `planned`; unsupported languages are `unknown`, never "resolved".
    `test_coverage` now reports the share of rows with a *resolved* test, with
    declared, resolved and planned counts, and no longer passes on declared
    references alone. Languages: Go, Python, TypeScript/JavaScript, Rust, Java/Kotlin,
    Gherkin. `--json` carries counts and the offending row IDs under
    `stats.references` and the check details.
  - References resolve against the project root (the directory of the RTMX
    config), not the working directory, so `health` gives the same answer from a
    subdirectory.
  - `rtmx verify --audit` uses the same resolver: it now reports test functions
    that are not defined in an existing file and labels planned rows.
  - Status is derived from verifiable evidence for closure. A COMPLETE row counts
    only when its test reference resolves to an existing test. A row with no test
    reference, or with a reference in a language rtmx cannot check and no recorded
    override, is shown as PARTIAL (REQ-MONO-072k). `rtmx verify`, MCP `verify` and
    `set_status` refuse to record COMPLETE in those cases. `health` warns about the
    COMPLETE rows that are excluded, so health and status agree.
  - `rtmx sync` never writes COMPLETE and never changes a COMPLETE row. An external
    closed issue is kept as an `external_claim:` note and does not change status.
    This applies to import, bidirectional sync and `--prefer-remote`
    (REQ-MONO-072l).
  - `rtmx status` and the MCP read tools do not count a COMPLETE row whose test
    reference does not resolve: it is reported as PARTIAL with reason
    `stale_test_reference`. `status` prints the excluded count and rows;
    `status --json` adds `references.{excluded,rows[]}` with class and detail.
    This applies in every attestation mode and is computed in memory (the CSV is
    never rewritten). `health` is unchanged and still reports the rows as
    blocking. `status` now resolves the database from the project root, so it
    works from a subdirectory.
  - `rtmx verify --update`/`--attest` and the MCP `verify` tool refuse to record
    COMPLETE (and never submit to the broker) for a requirement whose test
    reference names a missing file or an undefined function; the row is recorded
    PARTIAL and the message names the problem and `rtmx audit refs --fix`. MCP
    `set_status` gives the same error when asked for COMPLETE. A reference in a
    language rtmx cannot check is refused unless `--allow-unknown-reference` is
    passed, which is recorded in the row's notes (`unchecked_test_reference`); the
    override never rescues a missing file or function. MCP `verify` now treats
    `test_function` lists (`A|B`) like the CLI.
  - `rtmx audit refs [--json]` runs the resolver without executing tests and
    exits 1 when any COMPLETE row has a missing file or function (REQ-MONO-072f).
  - `rtmx audit refs --fix` scans test files for requirement markers and rebinds
    unresolved rows, relocates tests that moved (unique definition only), demotes
    COMPLETE rows with no discoverable test to PARTIAL with a
    `stale_test_reference` note, and leaves in-progress rows alone. It writes a
    backup next to the database first, never deletes rows, is idempotent, asks
    for confirmation unless `--yes`, and supports `--dry-run` (REQ-MONO-072h).
  - `rtmx audit refs --fix --demote-unverified` demotes only the COMPLETE rows
    that status excludes for lack of a verifying test reference (REQ-MONO-072m).
    It never rebinds or relocates, so it is the reviewable migration; rebinds
    stay a separate decision.
  - TypeScript/JavaScript references match like Playwright `--grep` and Jest
    `-t`: the name may be a substring of a `test`/`it`/`describe` title.
  - A module path that does not exist under the project may resolve against an
    enclosing RTMX workspace root (paths escaping every root are still rejected).
  - `rtmx verify` treats `test_function` lists (`A|B`) as all-must-pass: a row is
    promoted only when every named test ran and passed.
  - `rtmx audit refs --fix --bind-unverified` binds a marker-backed test (or the
    unique definition of the named function) to rows demoted by
    `--demote-unverified`. The row stays PARTIAL; `rtmx verify` promotes it after
    running the test (REQ-MONO-072m).
  - Parent rows (validation method `Child Requirements`, with dependencies) have
    no test of their own: they are COMPLETE exactly when every child is COMPLETE
    after the reference view. `status`, MCP reads and `rtmx verify --update` all
    apply the rule; `status --json` lists `references.derived`, and verify writes
    the derived status (and withdraws a COMPLETE whose child is not). Health no
    longer warns that such a parent has no test (REQ-MONO-072n).
  - Tests for the CI and release requirements parse the real workflows, GoReleaser
    config and scripts and run the pipeline's own bash steps against the built
    binary (PR diff and health, marker compliance, smoke test, install-script
    syntax, release notes). `RTMX_CROSS_BUILD=1` also compiles all five target
    platforms.

### Changed

- COMPLETE rows that have no test reference, or whose reference is in an
  unsupported language without an override, now count as PARTIAL in `status`.
  Existing databases will show lower completion until the rows are reviewed
  (see `rtmx status --json` `references.rows`).
- The browser page shown after `rtmx login` / `rtmx auth login` (managed and OIDC
  loopback callbacks) is now a styled page matching the rtmx.ai dark theme
  instead of raw HTML or plain text. It is fully self-contained (no network
  fetches), HTML-escapes provider error text, returns 400 on failures, sends
  `no-store`/`no-referrer` and a strict CSP, and scrubs the callback query string
  (session token or code) from the address bar.

- Existing databases may now report blocking `test_references` failures where COMPLETE
  rows cite tests that never existed. This is the check working; rebind or demote
  those rows with `rtmx audit refs --fix`.
- Attestation records gain a signed `repo_id` field. Existing 2.0.x records
  still verify but are reported as `legacy_attestation` and do not satisfy
  `required` mode.
- Broker daemon packaging runs in registry mode (`--registry`) instead of a
  single global `go test ./...`. `--command` remains for fixed-fleet use.

### Fixed

- `rtmx verify --attest` in a monorepo subdirectory refused to attest after any run that rewrote `.rtmx/verify.meta`: `git status` paths are repository-relative and the RTM-directory exemption was project-relative, so it never matched. Paths are now translated; a change outside the project still counts.
- The "enable the broker" hint is no longer printed when attestation failed for a reason that has nothing to do with the broker (uncommitted changes, no commit).
- Sync (`rtmx-sync`) verified only four fields with Python JSON escaping, so it
  rejected every attestation carrying `repo_id` and any command containing `&`,
  `<`, or `>`. It now reproduces the Go canonical bytes and is tested against a
  Go-signed fixture shared through `system/contracts/fixtures/`.
- `rtmx broker register` failed on user-owned repositories when elevated: git rejected
  them as dubious ownership. The identity lookup now trusts the directory for that
  one read-only command.
- The published attestation contract rejected every record the emitter wrote
  (`repo_id` was missing and additional properties are forbidden).
- `TestStatusStalenessWarning` no longer depends on the checkout having history.
- Derived parent rows are exempt from attestation instead of being reported as
  unattested or refused (REQ-MONO-072n).

- `.github/workflows/rtmx-pr.yml` always reported the health status as `unknown`
  and could write a malformed `GITHUB_OUTPUT`: it called `rtmx health --format json`
  (the flag is `--json`), parsed output that has a trailing `Error:` line, and
  mapped status names (`healthy`, `degraded`) that rtmx does not emit (`HEALTHY`,
  `WARNING`, `UNHEALTHY`). The PR comment now shows PASS, WARN or FAIL (REQ-CI-002).
- `TestV1ReleaseGate` counted its own requirement (REQ-REL-007, and REQ-GO-047)
  among the PARTIAL rows it requires to be zero, so once one of them was PARTIAL
  it could never pass and `verify` could never promote it. The gate now ignores
  the requirements it verifies.
- `REQ-BENCH-012` (real YAML parser for benchmark configs) was recorded COMPLETE
  although `run-benchmark.sh` still parses configs with grep/sed/awk; it is MISSING.

### Known limitations

- The default will flip to `required` in a later major release.
- Windows broker transport is not part of 2.1.
- Per-requirement gates are still computed from the shared test run; the broker
  does not yet decide which tests belong to which requirement (REQ-MONO-072e).

## [2.0.4] - 2026-11-12

### Fixed

- **Broker socket mode 0666** — the unix socket is dialed by the developer
  login user; mode 0660 left `rtmx broker status` / `verify` unable to connect
  after a successful install. The signing key remains mode 0600 verifier-owned.

## [2.0.3] - 2026-11-12

### Fixed

- **Broker install creates `rtmx-verify` and runtime dirs** — `rtmx broker
  install` on macOS/Linux now creates the verifier account/group,
  `/var/run/rtmx`, and `/var/lib/rtmx/work`, chowns the signing key, and fails
  if the LaunchDaemon/systemd unit does not become reachable (was reporting
  success while launchd exited 78 / EX_CONFIG).

## [2.0.2] - 2026-11-07

### Changed

- **Automatic broker enablement (REQ-MONO-069j)** — Homebrew `post_install` and
  deb/rpm `postinstall` enable or reload the packaged broker. If it is still
  missing, the first `rtmx verify` elevates once; steady-state verify does not
  prompt.

## [2.0.1] - 2026-11-07

### Added

- **Packaged verification broker** — every rtmx release/Homebrew formula ships
  the `verify` daemon next to the CLI. Enable once with
  `sudo rtmx broker install` (or `upgrade` after formula bumps).
  `rtmx broker status` reports reachability. `rtmx verify` never prompts for
  Admin (REQ-MONO-069j).

## [2.0.0] - 2026-11-07

### Changed

- **Verification moat (breaking)** — COMPLETE status requires a verifying
  attestation signature. A results file alone cannot set COMPLETE
  (`rtmx verify --results`, REQ-MONO-069e). `rtmx status` counts COMPLETE only
  with a verifying signature (REQ-MONO-069f).
- Attestation contract, proof bundles, and local/CI/air-gap broker paths ship
  for independent verification (REQ-MONO-064–069).

### Added

- Verifier broker packaging (launchd / systemd / Windows service ACL contracts).
- Ed25519 attestation sign/verify over requirement, commit SHA, command, and
  output hash.

## [1.12.5] - 2026-10-04

### Fixed

- Security CI is a hard gate again: pin `govulncheck@v1.7.0` (Go 1.25) and drop
  `continue-on-error`. Import persist failure test uses an injectable saver so
  Windows is covered without skipping on NTFS chmod behavior.

## [1.12.4] - 2026-10-04

### Fixed

- Windows CI: `USERPROFILE` for Asana connect tests, CRLF-tolerant ADR-0007
  status check.

## [1.12.3] - 2026-10-04

### Fixed

- Remaining golangci-lint errcheck findings (`plan_parallel`, `webs`, migrate
  `Close`). Security job continues if `govulncheck` install fails.

## [1.12.2] - 2026-10-04

### Fixed

- golangci-lint errcheck/unused/staticcheck findings that failed v1.12.1 CI.

## [1.12.1] - 2026-10-04

### Fixed

- Compile `WorktreeRegistry` so `internal/orchestration` tests and lint typecheck.
- `TestReconcileCommand` accepts both "reciprocal" and "reciprocity" so a live
  database with outstanding reciprocity issues does not fail CI.

## [1.12.0] - 2026-10-04

### Added

- **Agent delivery science (REQ-ORCH-023*)** — warn-first `rtmx delivery-check`
  (one PR per REQ, one commit per AC; `--strict` fails). `rtmx loop tick`
  next+claims+decomposes and re-decomposes from `.rtmx/delivery/` notes.
  Trade checkpoints (`rtmx trade open|list|resolve`, `.rtmx/trades/`) set
  `trade_required` on the loop plan. MCP scientific tools: `loop_tick`,
  `decompose`, `hygiene`, `cycles`, `webs`, `context`, `delivery_check`,
  `trade_*` (no `run_cli`).
- **Agent delivery loop (REQ-ORCH-019–022, REQ-MCP-012)** — falling-edge
  `rtmx loop`, `decompose`, init-time delivery rule, open-PR skip on `next`,
  MCP `next` delivery plan.
- **SaaS connections** — `rtmx connect` / `rtmx connections` including Asana
  OAuth via the managed vault (REQ-MONO-026).
- **Document-model track (REQ-DATA-002–006)** — opt-in AC-matrix verify,
  JSONL+MD helpers, MCP AC gaps/bindings. CSV v1 unchanged.

## [1.11.0] - 2026-08-23

### Added

- **Managed room sync** — `rtmx sync --sync-url --token` (or `RTMX_SYNC_TOKEN`)
  joins a tenant-isolated rtmx-sync collaboration room, pushes/pulls CRDT
  state, and persists the merge to CSV. `rtmx serve --sync-url` follows the
  room into the dashboard database. Close code 4402 is reported as an
  entitlement failure (REQ-SYNC-002, REQ-SYNC-003).

### Fixed

- Sync export external-id persistence (REQ-SYNC-001a) first shipped in this
  tag (was already on main after v1.10.0; no separate v1.10.1 GitHub release).


## [1.10.1] - 2026-08-05

### Fixed

- **Sync export now persists remote keys before reporting success.** Successful
  Jira and issue-tracker creates immediately checkpoint the returned key in the
  requirement's `external_id`, so a repeated export updates the existing item
  instead of creating a duplicate. Empty keys are rejected, and a local save
  failure stops further exports while reporting the created remote key for
  recovery. (REQ-SYNC-001a)

## [1.8.0]

### Added

- **`rtmx from-pytest` accepts multiple test paths.** Previously it scanned and
  ran only a single path (default `tests`), so a multi-package layout — a
  top-level `tests/` plus `packages/*/tests/` — could not be reconciled in one
  invocation (the other packages were silently never scored). It now accepts one
  or more paths (`rtmx from-pytest tests packages/foo/tests packages/bar/tests`)
  and scans + runs all of them.

### Fixed

- **Path-qualified JUnit join.** Test results are now matched to scanned markers
  by repo-relative file path first, falling back to the bare function name. This
  prevents a passing test in one file from being mis-attributed to a same-named
  test in another file — a real hazard once a multi-package tree is scanned.

## [1.7.0]

### Fixed

- **`rtmx from-pytest` now carries marker dimensions and omits skipped tests.**
  The JUnit-based pytest path emitted dimensionless results and recorded
  `skipif`/`xfail` tests as failures. It now maps each test's
  `scope_*`/`technique_*`/`env_*` pytest markers into the results schema's
  `scope`/`technique`/`env` fields (e.g. `scope_unit` → `unit`,
  `env_static_field` → `static_field`), so projects using a multi-dimensional
  completeness policy can reach COMPLETE from the pytest path; and it omits
  skipped tests entirely so a hardware-gated `skipif` no longer downgrades a
  requirement. (REQ-LANG-004)

## [1.4.0] - 2026-06-04

### Added

- **`rtmx hygiene` command** — reports requirement actionability and traceability
  hygiene findings (effort bounds, generic owners, missing test mappings, missing
  external IDs, generic acceptance criteria, and dependency cycles), with JSON
  output, strict mode, a configurable effort range, and a `hygeine` typo alias.
  (REQ-HYGIENE-001)

### Changed

- Bump dependencies: `spf13/cobra` 1.8.0 → 1.10.2; CI actions `setup-go` 5.5 → 6.4,
  `github-script` 8 → 9, and `goreleaser-action` 6 → 7.

### Fixed

- `TestStaleTestReferences` now parses the RTM database with `encoding/csv`, so
  quoted fields containing commas (e.g. a `target_value` listing items) no longer
  shift column alignment and produce false stale-reference failures.

## [1.3.0] - 2026-06-04

### Added

- **Configurable completeness policy** for closed-loop verification
  (`rtmx.completeness`). Projects can now declare a multi-dimensional definition
  of "done": `policy: combinations` marks a requirement COMPLETE only when its
  passing tests cover at least `min_combinations` distinct tuples of the
  configured `dimensions` (a subset of `scope`, `technique`, `env`); otherwise it
  is PARTIAL. The default `policy: simple` preserves the historical
  single-passing-test rule, so existing projects are unaffected. This composes
  with the `phoenix`, `do178c`, and `iso26262` schemas, whose dimensional markers
  can now gate completion. Applies to the cross-language results path
  (`rtmx verify --results`); the native go-test path keeps the simple rule.
  `require_all_pass` (default true) still downgrades COMPLETE to PARTIAL on any
  failing test. (REQ-VERIFY-009)
- **Configurable dimension vocabularies** (`rtmx.completeness.vocabulary`).
  Projects can extend the accepted `scope`/`technique`/`env` marker values for
  results validation, so schema-specific values (e.g. the `phoenix` schema's
  `static_field`/`dynamic_field`, or custom `.rtmx/schema.yaml` values) validate
  instead of being rejected. Built-in vocabularies are preserved when unset.
  (REQ-VERIFY-010)

## [1.0.0] - 2026-05-10

v1.0.0 signals API stability for the RTMX CLI. The public surface -- commands,
flags, CSV format, config schema, exit codes, and --json output -- is now
covered by semantic versioning guarantees.

### Added

- **42 CLI commands** covering the full requirements traceability lifecycle:
  init, setup, status, backlog, deps, cycles, health, verify, release (gate,
  assign, scope), plan, forecast, adapt, next, merge, tui, serve, install,
  context, reconcile, plugin, migrate, and more
- **Multi-agent orchestration** with atomic claim/release, worktree binding,
  batch claiming, and merge validation for parallel AI-assisted development
- **MCP server** with 10 tools (status, backlog, health, deps, cycles, next,
  verify, add, update, transition) for AI agent integration
- **Schema plugin framework** with 4 built-in schemas (core, phoenix, do178c,
  iso26262) and YAML custom schema support via .rtmx/schema.yaml
- **16 language scanners** (Go, Python, Rust, TypeScript, Java, C#, Ruby,
  Swift, Kotlin, Scala, C/C++, Zig, Elixir, Haskell, Lua, Bash) for
  cross-language requirement marker detection
- **Release planning** with version assignment, scope visualization, gate
  verification, and version policy enforcement
- **Forecasting** with Monte Carlo simulation, velocity tracking, confidence
  intervals, and burndown/burnup projections
- **GitHub and Jira adapters** for bidirectional issue synchronization
- **Database schema migration** with automatic column detection and upgrade
- **Verify --audit** for detecting stale references and false positives
- **GPG-signed releases** with SBOM (SPDX), checksums, and verification
- **Cross-platform distribution**: Linux/macOS/Windows (amd64+arm64),
  Homebrew tap, Scoop bucket, .deb/.rpm packages, Docker images, npm wrapper
- **Homebrew-core formula** (Formula/rtmx.rb) for `brew install rtmx`
- **APT repository tooling** (scripts/apt-repo.sh) for `apt install rtmx`
- **Claude Code integration** with hooks, context injection, and skill pack
- **10 AI agent configurations** (Claude, Cursor, Copilot, Cline, Windsurf,
  Aider, Amazon Q, Gemini, Zed, Continue)
- **OpenZiti zero-trust networking** support for air-gapped deployments
- **Web dashboard** (rtmx serve) and terminal dashboard (rtmx tui)
- **BDD feature specs** with Gherkin acceptance criteria
- **Benchmark framework** with regression detection, tolerance bands, and
  CI integration

### Changed

- README rewritten as Show HN landing page with workflow diagrams and
  install-to-value flow
- Version policy now enforces semantic versioning based on category-driven
  increment rules

### Migration from Python CLI

The Go CLI achieves full feature parity with the Python CLI. Migration:

```bash
pip uninstall rtmx        # Remove Python CLI
brew install rtmx-ai/tap/rtmx  # Install Go CLI
rtmx migrate              # Convert any Python-era config
```

See docs/MIGRATION.md for details.

## [0.3.0] - 2026-05-02

### Added

- Release planning commands (release gate, assign, scope)
- Version filtering and assignment
- Gate verification with pre-tag hook

## [0.2.0] - 2026-04-15

### Added

- Multi-language scanner support (16 languages)
- GitHub and Jira adapter integration
- Verify --audit for stale reference detection

## [0.1.0] - 2026-02-17

### Added

- Initial Go CLI release, architectural transition from Python
- Core commands: init, status, backlog, deps, cycles, health, verify
- CSV database parser with full Python format compatibility
- Graph algorithms (Tarjan SCC, topological sort, critical path)
- GoReleaser with signed binaries and SBOM

[2.0.4]: https://github.com/rtmx-ai/rtmx/releases/tag/v2.0.4
[2.0.3]: https://github.com/rtmx-ai/rtmx/releases/tag/v2.0.3
[2.0.2]: https://github.com/rtmx-ai/rtmx/releases/tag/v2.0.2
[2.0.1]: https://github.com/rtmx-ai/rtmx/releases/tag/v2.0.1
[2.0.0]: https://github.com/rtmx-ai/rtmx/releases/tag/v2.0.0
[1.12.5]: https://github.com/rtmx-ai/rtmx/releases/tag/v1.12.5
[1.0.0]: https://github.com/rtmx-ai/rtmx/releases/tag/v1.0.0
[0.3.0]: https://github.com/rtmx-ai/rtmx/releases/tag/v0.3.0
[0.2.0]: https://github.com/rtmx-ai/rtmx/releases/tag/v0.2.0
[0.1.0]: https://github.com/rtmx-ai/rtmx/releases/tag/v0.1.0
