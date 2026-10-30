# Test262 conformance suite

[Test262](https://github.com/tc39/test262) is the official ECMAScript
conformance suite. Mycel's JS environment is built on goja, so test262 is the
authoritative measure of language-level correctness.

The runner lives in `js/test262_runner_test.go` and expects a test262 checkout
at `/home/scott/Repo/test262` (override with `-test262-root`).

## Running

```sh
# Whole suite (about 50s on this machine)
go test ./js -run '^TestTest262Suite$' -count=1 -timeout 60m

# One area, with per-test logging
go test ./js -run '^TestTest262Suite$' -count=1 -v \
  -test262-filter='^built-ins/Array/' -test262-verbose

# One shard
go test ./js -run '^TestTest262Suite$' -count=1 -test262-shard=1/8

# All shards in parallel and an aggregate summary
scripts/run_test262.sh

# Focus on the normative core (skip Temporal and ECMA-402)
scripts/run_test262.sh -test262-exclude='^(built-ins/Temporal|intl402/)'
```

Useful flags:

| Flag | Meaning |
| --- | --- |
| `-test262-root` | test262 checkout (default `/home/scott/Repo/test262`) |
| `-test262-filter` | regexp of test paths to include |
| `-test262-exclude` | regexp of test paths to skip |
| `-test262-shard=i/n` | run one deterministic shard |
| `-test262-limit` | stop after N files (useful while iterating) |
| `-test262-timeout` | per-variant execution limit (default 5s) |
| `-test262-verbose` | log PASS/SKIP lines and the start of each test |
| `-test262-staging` | include non-normative `staging/` tests |

## What the runner implements

- YAML frontmatter parsing: `includes`, `flags` (`onlyStrict`, `noStrict`,
  `raw`, `async`, `module`), `features`, and `negative` (`phase`, `type`).
- Sloppy and strict variants of every eligible test.
- Harness loading (`sta.js`, `assert.js`, plus declared includes).
- `$DONE`/`print` handling for asynchronous tests.
- A `$262` host object: `global`, `evalScript`, `gc`, `getGlobal`, stubs for
  `detachArrayBuffer`, `createRealm` and `agent`.
- Negative tests: parse-phase and runtime-phase errors are matched by name.
- Per-test panic recovery and a watchdog interrupt, so one bad test cannot take
  down the suite.

## Current unsupported host features (reported as skips)

goja does not expose these host capabilities, so tests that need them are
counted as skipped with an explicit reason:

- ES modules (`flags: [module]`)
- `$262.agent` / Atomics agent helpers
- ArrayBuffer detachment (`$262.detachArrayBuffer`)
- `$262.createRealm`
- Annex B `IsHTMLDDA`

The suite also reports failures for language features goja does not implement
yet (for example Temporal, ECMA-402/Intl, async generators in class methods,
and newer proposal built-ins). Those are real gaps rather than runner errors.
