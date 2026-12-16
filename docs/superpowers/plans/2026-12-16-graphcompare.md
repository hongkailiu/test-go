# Graph Compare Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A `go test`-based tool that verifies the reimplemented Cincinnati ("go-v2") on INTEGRATION serves the same update graph as STAGE (golden), semantically, per node.

**Architecture:** Logic lives in package `pkg/graphcompare` (fetch, compare, channel expansion, env config, report rendering). `integration_test.go` is a thin gate on `CINCINNATI_COMPARE=1` that fetches both sides per (channel, arch) combo, runs `Compare`, prints a report, and fails on any diff. Graph JSON types come from CVO's `pkg/cincinnati` via direct import.

**Tech Stack:** Go 1.26.6, module `github.com/hongkailiu/test-go`, `github.com/openshift/cluster-version-operator` (types only, pinned to master pseudo-version of commit 85a631911), `golang.org/x/mod/semver`, stdlib `net/http` + `archive/tar` + `compress/gzip`.

**Spec:** `docs/graphcompare.md` — read it before starting. It is the source of truth for every decision referenced below as "decision N".

## Global Constraints

- Endpoints: `/api/upgrades_info/graph?channel=…&arch=…` and `/api/upgrades_info/graph-data`; **no auth**; `User-Agent: cincinnati-graphcompare`; `Accept: application/json`.
- HTTP client: 60s timeout; 64 MiB body limit on graph responses.
- Env vars (exact names/defaults): `CINCINNATI_COMPARE_REFERENCE` default `https://api.stage.openshift.com`; `CINCINNATI_COMPARE_CANDIDATE` default `https://api.integration.openshift.com`; `CINCINNATI_COMPARE_CHANNEL` default `stable`; `CINCINNATI_COMPARE_ARCH` default `multi`; `CINCINNATI_COMPARE_VERSION` default empty (= all nodes).
- Live test runs only when `CINCINNATI_COMPARE=1` is set; unit tests run offline, no network.
- Strict symmetric comparison (decision 4): any diff in either direction fails.
- Payloads (`Node.Image`) compared; metadata, node ordering, edge index representation, conditionalEdge grouping NOT compared.
- Channels: bare token without `-` = prefix, expanded via the **reference** instance's graph-data tar.gz (`channels/*.yaml` basenames); tokens with `-` used literally; comma-separated mix; zero expansion is a hard error (decision 6); literal tokens not validated.
- `CINCINNATI_COMPARE_VERSION`: comma-separated **full** release versions, exact match; invalid string or version absent from both graphs = usage error, fail fast with a clear message (decision 5).
- Both-graphs-empty combos: report `EMPTY`, count as PASS (decision 7).
- Diff output per combo capped at 50 entries, then "+N more".
- Sequential fetching; no concurrency.
- No CI wiring; deliverable is tool + docs.
- Commit after every task; commit messages end with the two trailers required by AGENTS.md (`Co-Authored-By: Inkling-2-Small <noreply@thinkingmachines.ai>` and `Agent: OpenCode`).

## Review Focus

Failure modes the spec implies but no happy-path task exercises — most likely first:

1. Both graphs empty for a combo (e.g. legacy `stable-4.1`) → report prints `EMPTY`, combo PASSES, exit code unaffected (decision 7). Pinned in Task 2 (`Result.BothEmpty`) and Task 4 (report prints `EMPTY`).
2. Graph-data tar.gz with `./channels/` leading prefix or stray dirs/non-channel files → expansion still finds `channels/*.yaml` basenames; missing/empty → hard error (decision 6). Pinned in Task 3.
3. Fail-fast usage error must not come from `go test`'s normal `t.Error` path in a way that later combos mask — unknown version fails the whole test with a clear message before diffs are reported (decision 5). Pinned in Task 2 (`Compare` returns error) + Task 4 (test treats it as fatal).
4. Conditional-risk status (`Conditions` in `configv1.ConditionalUpdateRisk`) differing between sides while intent (URL/Name/Message/matchingRules) is identical → no diff (my call, decision 9). Pinned in Task 2.
5. Malformed graphs: duplicate version node, edge index out of range → `Compare`/`newIndex` surfaces an error; integration test fails loudly, never silently passes. Pinned in Task 2; existing `newIndex` error behavior must survive the type migration.

## File Structure

- `pkg/graphcompare/graph.go` — `FetchGraph` only (decode into `cincinnati.Graph`). Local Graph/Node/Edge/Risk types deleted.
- `pkg/graphcompare/compare.go` — index + `Compare(...) (*Result, error)` + `Diff`/`DiffKind`/`Result` + `sortVersions`.
- `pkg/graphcompare/channels.go` — `FetchChannelNames`, `ExpandChannels`.
- `pkg/graphcompare/config.go` — `Config`, `ConfigFromEnv`.
- `pkg/graphcompare/report.go` — `WriteReport` (caps diffs at 50, prints `EMPTY`).
- `pkg/graphcompare/integration_test.go` — `TestGraphCompare` (gated on `CINCINNATI_COMPARE=1`).
- `pkg/graphcompare/compare_test.go`, `channels_test.go`, `config_test.go`, `report_test.go` — offline unit tests.
- `docs/graphcompare.md` — spec (already approved; committed in Task 1).
- `README.md` — how to run (empty today; intentionally).

---

### Task 1: Commit spec + add CVO dependency, migrate to CVO graph types

**Files:**
- Modify: `pkg/graphcompare/graph.go` (delete local types, keep `FetchGraph`, decode `cincinnati.Graph`)
- Modify: `pkg/graphcompare/compare.go` (adapt to CVO types)
- Create: `go.sum` (via `go mod tidy`)
- Commit: `docs/graphcompare.md`, `docs/superpowers/plans/2026-12-16-graphcompare.md`

**Interfaces:**
- Produces: `func FetchGraph(ctx context.Context, client *http.Client, route, channel, arch string) (*cincinnati.Graph, error)` where `cincinnati` is `github.com/openshift/cluster-version-operator/pkg/cincinnati`.
- Produces (unchanged signature, carried into Task 2): `func Compare(channel, arch string, reference, candidate *cincinnati.Graph, versionsOfInterest []string) *Result` — temporarily keeping the `*Result`-only return; Task 2 changes it to return `error` as well.

- [ ] **Step 1: Commit the approved spec and this plan**

```bash
git add docs/graphcompare.md docs/superpowers/plans/2026-12-16-graphcompare.md
git commit -m "docs: add graphcompare spec and implementation plan

Co-Authored-By: Inkling-2-Small <noreply@thinkingmachines.ai>
Agent: OpenCode"
```

- [ ] **Step 2: Add the CVO dependency, pinned to the reviewed commit**

Run: `go get github.com/openshift/cluster-version-operator@85a631911094c8a69d67c16fe1d2ee1bbe6cf0bf`
Expected: go.sum created/updated; module resolves. If the pseudo-version cannot be resolved (proxy/offline), fall back to `go get github.com/openshift/cluster-version-operator@master` and record the resolved version in the commit message.

- [ ] **Step 3: Rewrite `graph.go`**

Keep `GraphEndpoint`, `GraphDataEndpoint`, `FetchGraph` (same fetch logic — timeout, UA, 64 MiB limit, status-code error path, `truncate`). Delete `Graph`, `Node`, `ConditionalEdge`, `ConditionalUpdate`, `ConditionalUpdateRisk`. `FetchGraph` now returns `*cincinnati.Graph`. The top-level `version` field in the JSON is ignored by CVO's type — do not re-add it.

- [ ] **Step 4: Adapt `compare.go` to CVO types**

Changes (no behavior change intended):
- `newIndex(g *cincinnati.Graph)`: node key `n.Version.String()`; duplicate detection unchanged (message may use the string).
- Edge indices: `e.Origin`, `e.Destination` instead of `e[0]`, `e[1]`.
- Payload: `n.Image` instead of `n.Payload`.
- `newRiskEntry`: risk is `configv1.ConditionalUpdateRisk`. Build the key from `URL`, `Name`, `Message`, and `canonicalJSON(risk.MatchingRules)` only — **strip `risk.Conditions`** (observation status, not intent; decision 9, my call). `canonicalJSON` works unchanged on the typed `[]ClusterCondition` (it round-trips through `encoding/json`; map keys are sorted). If `canonicalJSON` fails, fall back to `string(risk.MatchingRules)` — that no longer compiles for a typed slice; instead fall back to `fmt.Sprintf("%v", risk.MatchingRules)`.
- `display` stays `risk.Name`, falling back to `risk.URL`.
- `Compare` signature: `reference, candidate *cincinnati.Graph`.
- Keep `golang.org/x/mod/semver` for sorting; keep `ensureV`.

- [ ] **Step 5: Tidy, build, and vet**

Run: `go mod tidy && go build ./... && go vet ./...`
Expected: success. Fix compile fallout only — no behavior changes, no new features.

- [ ] **Step 6: Commit**

```bash
git add go.mod go.sum pkg/graphcompare/graph.go pkg/graphcompare/compare.go
git commit -m "graphcompare: reuse CVO cincinnati graph types

Co-Authored-By: Inkling-2-Small <noreply@thinkingmachines.ai>
Agent: OpenCode"
```

---

### Task 2: Compare behavior — usage errors, BothEmpty, conditions-stripped risk keys (TDD)

**Files:**
- Modify: `pkg/graphcompare/compare.go`
- Create: `pkg/graphcompare/compare_test.go`

**Interfaces:**
- Consumes: `cincinnati.Graph`, `newIndex` (Task 1).
- Produces: `func Compare(channel, arch string, reference, candidate *cincinnati.Graph, versionsOfInterest []string) (*Result, error)`. `error` is non-nil only for usage errors (decision 5): a requested version (full-semver-valid — validated in config, Task 3) is present in **neither** graph. On usage error, `Result` may be non-nil but callers must treat `error` as fatal.
- Produces: `Result` gains one field: `BothEmpty bool` — true when both graphs have zero nodes (decision 7 detection).
- Produces: existing `DiffKind` values unchanged; `OK()` unchanged.

- [ ] **Step 1: Write failing tests** in `compare_test.go`. Build graphs programmatically (small helper `testGraph(t, nodes, edges, conditionalEdges)`), decode one JSON fixture to pin wire compat (inline literal, e.g. 2 nodes / 1 edge / 1 conditionalEdge with 1 risk with `matchingRules: [{"type":"Always"}]`). Cover:
  1. `TestCompareEqualGraphs` — identical graphs → no diffs, `BothEmpty` false.
  2. `TestCompareNodeMissing` — node only in reference → `node-missing` diff; only in candidate → also `node-missing` (strict symmetric).
  3. `TestComparePayloadMismatch` — same version, different `Payload` → `payload-mismatch`.
  4. `TestCompareUnconditionalExtraAndMissing` — asymmetric edges both directions.
  5. `TestCompareConditionalRiskMissingAndExtra` — risk only on one side of a shared conditional update.
  6. `TestCompareRiskConditionsIgnored` — same risk intent, different `Conditions` slice → no diff. **(Review Focus #4)**
  7. `TestCompareReorderedRisksAndEdges` — risks and edges listed in different order → no diffs.
  8. `TestCompareUnknownVersionUsageError` — `versionsOfInterest: []string{"4.99.1"}` absent both sides → non-nil error; message contains `4.99.1`. **(Review Focus #3)**
  9. `TestCompareBothEmpty` — two empty graphs, no versions requested → no diffs, `BothEmpty` true; with one requested version → usage error. **(Review Focus #1)**
  10. `TestCompareMalformedGraph` — duplicate version node and edge index out of range → error path (extend `newIndex` callers; `Compare` currently returns `*Result` with a `NodeMissing`-kind diff for invalid graphs — change `Compare` to propagate `newIndex` errors as Go `error` instead of faking a diff). **(Review Focus #5)**
  11. `TestCompareVersionScoping` — restricting to one version limits `ComparedNodes` and diffs.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./pkg/graphcompare/ -run 'TestCompare' -v`
Expected: compile errors / FAILs (e.g. `Compare` returns 2 values).

- [ ] **Step 3: Implement**

Change `Compare` to return `(*Result, error)`:
- `newIndex` errors → return `nil, err` (update call sites; drop the fake `NodeMissing` diff).
- After scope computation: for each requested version, if absent from both indices' node maps → collect; if any, return `nil, fmt.Errorf("requested version(s) not found in either graph: %s", strings.Join(missing, ", "))` (wrap in a named `UsageError` type so the test can `errors.As` it).
- Set `res.BothEmpty = len(refIdx.nodes) == 0 && len(candIdx.nodes) == 0`.
- Everything else unchanged.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./pkg/graphcompare/ -run 'TestCompare' -v`
Expected: PASS (all 11).

- [ ] **Step 5: Commit**

```bash
git add pkg/graphcompare/compare.go pkg/graphcompare/compare_test.go
git commit -m "graphcompare: usage errors, BothEmpty detection, strict compare tests

Co-Authored-By: Inkling-2-Small <noreply@thinkingmachines.ai>
Agent: OpenCode"
```

---

### Task 3: Channel expansion and env config (TDD)

**Files:**
- Create: `pkg/graphcompare/channels.go`
- Create: `pkg/graphcompare/channels_test.go`
- Create: `pkg/graphcompare/config.go`
- Create: `pkg/graphcompare/config_test.go`

**Interfaces:**
- Produces: `func FetchChannelNames(ctx context.Context, client *http.Client, route string) ([]string, error)` — GETs `route + GraphDataEndpoint`, gunzips + untars in memory, returns sorted unique basenames of `channels/*.yaml` with the `.yaml` suffix stripped. Client may be nil (defaults to 60s timeout). 64 MiB limit applies. **(Review Focus #2)**
- Produces: `func ExpandChannels(patterns []string, available []string) ([]string, error)` — for each pattern: if it contains `-`, use literally; else select `available` channels equal to or prefixed by `pattern` (`strings.HasPrefix`); union all selections, dedupe, sort. If any bare pattern selects nothing → error naming the pattern. Literal tokens never error and are never validated (decision 6).
- Produces: `type Config struct { Reference, Candidate string; Channels, Archs, Versions []string }` and `func ConfigFromEnv(getenv func(string) string) (Config, error)` — reads `CINCINNATI_COMPARE_*` with defaults (Global Constraints); splits comma-separated values, trims spaces, drops empties; each `Versions` entry must parse as a full semver (`semver.IsValid("v"+v)` after `ensureV`-style normalization — accept `4.19.2`, reject `4.19` and garbage); empty `Versions` = all nodes. On any invalid value, return a descriptive error (this is the usage-error path for malformed input; the not-found-in-either-graph check stays in `Compare`).

- [ ] **Step 1: Write failing tests**

`channels_test.go`:
1. `TestFetchChannelNames` — build an in-memory tar.gz (helper writes `channels/stable-4.19.yaml`, `channels/fast-4.20.yaml`, a `./channels/stable-4.18.yaml` entry with leading `./`, and junk `README.md`), serve via `httptest.Server`, expect `[fast-4.20 stable-4.18 stable-4.19]`. **(Review Focus #2)**
2. `TestFetchChannelNamesEmpty` — tar.gz with no `channels/*.yaml` → error. **(Review Focus #2)**
3. `TestExpandChannelsPrefix` — `stable` over `[fast-4.20 stable-4.18 stable-4.19]` → `[stable-4.18 stable-4.19]`.
4. `TestExpandChannelsZeroExpansion` — `bogus` → non-nil error naming `bogus`. **(Review Focus #2)**
5. `TestExpandChannelsLiteral` — `stable-4.19` (has `-`) and even `bogus-9.99` pass through literally, no error; mixed `stable,fast-4.20` union + dedupe + sort.

`config_test.go`:
6. `TestConfigDefaults` — empty env → `Reference: https://api.stage.openshift.com`, `Candidate: https://api.integration.openshift.com`, `Channels: [stable]`, `Archs: [multi]`, `Versions: nil`.
7. `TestConfigParsing` — comma-separated with spaces (`"stable-4.19, fast-4.20"`), overrides honored.
8. `TestConfigInvalidVersion` — `CINCINNATI_COMPARE_VERSION=4.19` → error; `4.19.2` → ok; `not-a-version` → error. Empty string → no versions, no error.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./pkg/graphcompare/ -run 'TestFetchChannelNames|TestExpandChannels|TestConfig' -v`
Expected: FAIL (files/functions don't exist).

- [ ] **Step 3: Implement** `channels.go` and `config.go` per the Interfaces block. Untar: iterate entries, normalize names (`strings.TrimPrefix(name, "./")`, skip dirs), match `channels/<base>.yaml` (exactly one path segment after `channels/`), strip `.yaml`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./pkg/graphcompare/ -run 'TestFetchChannelNames|TestExpandChannels|TestConfig' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/graphcompare/channels.go pkg/graphcompare/channels_test.go pkg/graphcompare/config.go pkg/graphcompare/config_test.go
git commit -m "graphcompare: channel prefix expansion and env config

Co-Authored-By: Inkling-2-Small <noreply@thinkingmachines.ai>
Agent: OpenCode"
```

---

### Task 4: Report rendering + gated integration test (TDD for report)

**Files:**
- Create: `pkg/graphcompare/report.go`
- Create: `pkg/graphcompare/report_test.go`
- Create: `pkg/graphcompare/integration_test.go`

**Interfaces:**
- Consumes: `Compare` (Task 2), `ConfigFromEnv` (Task 3), `FetchChannelNames`/`ExpandChannels` (Task 3), `Result`/`Diff`.
- Produces: `func WriteReport(w io.Writer, res *Result)` — prints channel/arch header; if `res.BothEmpty`, prints `EMPTY (both graphs empty)` and returns; otherwise prints `PASS` or one line per diff (`<kind> <version>: <detail>`), capped at 50 lines, then `+N more`. If `res.ComparedNodes == 0 && !res.BothEmpty` (requested-version case is unreachable — usage errors return early — but defensive: print `no nodes compared`).
- Produces: `TestGraphCompare` — skips with a message unless `os.Getenv("CINCINNATI_COMPARE=1") == "1"`.

- [ ] **Step 1: Write failing tests** in `report_test.go`: PASS case, EMPTY case (`BothEmpty: true` → contains `EMPTY`, no diff lines), FAIL case with 60 diffs → exactly 50 `<kind>` lines + `+10 more`, FAIL case with few diffs lists all.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./pkg/graphcompare/ -run TestWriteReport -v`
Expected: FAIL.

- [ ] **Step 3: Implement `WriteReport`** and make tests pass.

Run: `go test ./pkg/graphcompare/ -run TestWriteReport -v`

- [ ] **Step 4: Implement `TestGraphCompare`** in `integration_test.go` (package `graphcompare_test`):
  1. If `CINCINNATI_COMPARE != "1"`, `t.Skip("set CINCINNATI_COMPARE=1 to run live graph comparison")`.
  2. `cfg, err := graphcompare.ConfigFromEnv(os.Getenv)`; on error `t.Fatal(err)` (usage error).
  3. Determine if any channel pattern lacks `-`; if so, `available, err := graphcompare.FetchChannelNames(ctx, nil, cfg.Reference)`; on error `t.Fatal` (fail fast — can't expand).
  4. `channels, err := graphcompare.ExpandChannels(cfg.Channels, available)` (pass nil `available` when no bare pattern — no graph-data fetch; literal patterns just pass through). On error `t.Fatal` (decision 6, hard error).
  5. For each `channel × arch` combo (sequential): fetch reference and candidate (`ctx` with 2-minute timeout overall; on fetch error `t.Errorf("%s/%s: fetch: %v", …)` and continue). Run `Compare`; on usage error `t.Fatalf` (fail fast, decision 5 — unknown version applies everywhere); on success `graphcompare.WriteReport(os.Stderr, res)`? No — print to test log via `t.Log` so `-v` shows it; `t.Errorf` if `!res.OK()` (with counts).
  6. Fail count is carried by `t.Errorf`; `go test` exits non-zero on any.

- [ ] **Step 5: Offline suite still green; vet**

Run: `go test ./... && go vet ./...`
Expected: `TestGraphCompare` skips; all unit tests PASS.

- [ ] **Step 6: Commit**

```bash
git add pkg/graphcompare/report.go pkg/graphcompare/report_test.go pkg/graphcompare/integration_test.go
git commit -m "graphcompare: report rendering and gated integration test

Co-Authored-By: Inkling-2-Small <noreply@thinkingmachines.ai>
Agent: OpenCode"
```

---

### Task 5: README + one live smoke run

**Files:**
- Modify: `README.md` (currently empty; adding content is intended — see spec, "README intentionally empty at user's request" referred to earlier state; confirm before overwriting if it gained content since)

- [ ] **Step 1: Write `README.md`**: what the tool is, the `CINCINNATI_COMPARE=1 go test ./pkg/graphcompare -run TestGraphCompare -v` command, all five env vars with defaults, what PASS/FAIL/EMPTY mean, exit code semantics, and a pointer to `docs/graphcompare.md` for design decisions.

- [ ] **Step 2: One live smoke run (network; optional but recommended)**

Run: `CINCINNATI_COMPARE=1 CINCINNATI_COMPARE_CHANNEL=stable-4.19 CINCINNATI_COMPARE_ARCH=multi go test ./pkg/graphcompare -run TestGraphCompare -v`
Expected: completes without fetch/expansion errors; diffs, if any, are real STAGE↔INTEGRATION drift — report them to the user verbatim; do **not** "fix" diffs by relaxing comparison rules.

If the machine has no network or the user prefers, skip and note it.

- [ ] **Step 3: Commit**

```bash
git add README.md
git commit -m "graphcompare: document running the comparison tool

Co-Authored-By: Inkling-2-Small <noreply@thinkingmachines.ai>
Agent: OpenCode"
```
