# Cincinnati instance comparison tool — design

Status: approved by user; implementation in progress.
Branch: `cincinnati-go-v2` (orphaned root commit `bf6d7548` "Add empty README.md";
`README.md` intentionally empty at user's request).

## Intent and why

Verify that the reimplemented Cincinnati ("go-v2") serves the right graph by
comparing it against a known-good instance. Given two instance routes, the
tool checks whether they return the same (or equivalent) graph for the
versions of interest. Reference = STAGE, the known-good golden instance.
Candidate = INTEGRATION, the instance under test.

## Decisions (from user Q&A)

1. **Form factor**: a Go *test* (`go test`). Comparison logic lives in a normal
   package (`pkg/graphcompare`); the test is a thin wrapper.
2. **Equivalence — semantic, per node**:
   - If version(s) of interest are given → compare that node's **direct
     updates**: unconditional edges + conditional edges **including risks**.
   - Otherwise → compare direct updates for **all nodes** in the graph.
3. **Payload digests are compared** (same release built differently → flag).
   Node **metadata**, node ordering, edge index representation, and
   conditionalEdge grouping are **not** compared.
4. **Divergence rule: strict symmetric** — for any (channel, arch, version)
   compared, the two graphs must match exactly; any diff in either direction
   fails the run. (User-confirmed.)
5. **Versions of interest**: env var `CINCINNATI_COMPARE_VERSION`,
   comma-separated **full release versions** (e.g. `4.19.2`), exact match.
   A version absent from both graphs of a combo skips that combo with a
   note; if the version is absent from **every** combo in the run, that is
   a **usage error** (fail with a clear message), not a diff. Default
   empty = all nodes. (Clarified after Task 4 review: per-combo fail-fast
   would make version scoping unusable with prefix channels like the
   default `stable`.)
6. **Zero-expansion is a hard error**: if a bare prefix expands to zero
   channels (e.g. graph-data layout changed or a filter bug), the run fails
   loudly. Literal channel tokens are **not** validated; a literal typo yields
   an empty-vs-empty comparison, which is noted (see below) but passes.
7. **Both-graphs-empty combos** (e.g. legacy `stable-4.1`…`stable-4.10`):
   **pass with a note** in the report (`EMPTY`), exit code unaffected.
8. No CI wiring in this work — the deliverable is the tool plus docs; it is
   run on demand (`CINCINNATI_COMPARE=1 go test …`).
9. **Reuse CVO's graph types**: `pkg/graphcompare` imports
   `github.com/openshift/cluster-version-operator/pkg/cincinnati` and uses
   `cincinnati.Graph` / `Node` / `Edge` / `ConditionalEdges` directly (user-decided).
   Consequences:
   - Node version is `blang/semver/v4` `semver.Version`; compare code converts
     with `.String()` and keeps string-keyed maps. Sorting can use the blang
     semver directly (drop `golang.org/x/mod/semver` if convenient).
   - `Edge` is `{Origin, Destination int}` (custom 2-int-array JSON codec) —
     `newIndex` uses `e.Origin` / `e.Destination`.
   - Payload is `Node.Image` (`json:"payload"`); metadata is
     `map[string]interface{}` and remains uncompared.
   - Top-level graph `version` field is absent from CVO's type — ignored on
     unmarshal, fine.
   - Risks are `configv1.ConditionalUpdateRisk` with typed
     `MatchingRules []ClusterCondition`; canonical-JSON risk keys still work
     (marshal the typed struct, sorted map keys). `Conditions` (risk status)
     rides along inside the risk struct and will be part of the comparison
     key — decide at plan time whether to strip `Conditions` from the key
     (it is observation status, not intent). Default: strip it, compare
     `URL`/`Name`/`Message`/`MatchingRules` only (my call).
   - The CVO HTTP client is **not** reused; our `FetchGraph` stays (unauthenticated,
     custom timeout/UA). Fetch decodes into `cincinnati.Graph`.
   - Typed decoding of `matchingRules` drops any rule fields CVO's
     `ClusterCondition` type doesn't know; forward-compatible rule fields are
     NOT compared. Accepted consequence of decision 9 (Task 1 review).
   - Conditional-edge From/To versions are normalised with a **strict**
     `blang/semver` `Parse` (canonical X.Y.Z(-pre)(+build) only); unparseable
     input falls back to the raw string and is then caught by the orphan
     check.
     Config versions (`CINCINNATI_COMPARE_VERSION`) are likewise strict —
     `v4.19.2` and `4.19.02` are rejected (decision 5).
   - Dependency weight accepted by user: direct import pulls CVO's module
     (openshift/api, library-go, …). Pin to a pseudo-version of master at
     review time (local clone at 85a631911).
10. **Parameter matrix**: two dimensions via env vars with defaults:
   - Channels (`CINCINNATI_COMPARE_CHANNEL`), default `stable`. Bare token
     without `-` = prefix, expanded via the *reference* instance's
     `GET /api/upgrades_info/graph-data` (`channels/*.yaml` basenames);
     tokens with `-` used literally; comma-separated mix allowed.
   - Archs (`CINCINNATI_COMPARE_ARCH`), default `multi`; comma-separated
     allowed.
11. **Routes**: `CINCINNATI_COMPARE_REFERENCE` (default
   `https://api.stage.openshift.com`, the golden instance) and
   `CINCINNATI_COMPARE_CANDIDATE` (default `https://api.integration.openshift.com`,
   the instance under test). Same names, different defaults than the original
   proposal.
12. **Endpoint**: `/api/upgrades_info/graph` only (not v1), **no auth**.
13. **Output**: human-readable diff report printed by the test; non-zero exit
   on mismatch (via `go test` failure). No `--json` report.
14. **CI gating**: the live-network integration test skips unless
   `CINCINNATI_COMPARE=1` is set. (`-short` is not used as a gate.) Unit
   tests with synthetic fixtures run unconditionally.
15. **Prefix expansion**: approved — bare `stable` downloads the reference's
    ~110 KB graph-data tar.gz; expands to ~23 stable channels including
    legacy 4.1–4.10 (which compare empty-vs-empty).

## Additional comparison choices (made during implementation; flagged to user)

- Risks compared as sets keyed by
  `url + name + message + canonical(matchingRules JSON)`; `risksKey` ignored.
- Requesting a version present on neither side — or an invalid full-version
  string — is a usage error (decision 5), not a diff.
- With several requested versions, each channel×arch combination compares the
  ones it contains and records the rest as skipped; it is a usage error only
  when none are present. The run fails if a requested version was compared in
  no combination at all.
- Conditional edge endpoints that are not nodes are a **hard error**:
  `Compare` fails that combo with a message naming the endpoint(s),
  independent of version scoping. No symmetric tolerance — any occurrence
  is a signal (user-directed change).
- HTTP client timeout 60s; 64 MiB body limit; User-Agent `cincinnati-graphcompare`.
- Sequential fetching (no concurrency).
- Diff output per query is capped (first ~50 diffs, then a "+N more" line) so a
  catastrophic graph does not flood the log. (Builder's call, see doc history.)

## Environment facts (verified against prod)

- `GET /api/upgrades_info/graph?channel=…&arch=…` on api.openshift.com /
  api.stage.openshift.com / api.integration.openshift.com:
  - 200 even for a bogus channel (body is an empty graph) — no error.
  - Top-level keys: `version, nodes, edges, conditionalEdges`. **No `channels`
    list in the response.**
  - Nodes carry only `version, payload, metadata`.
  - `edges` are `[fromIdx, toIdx]` into `nodes`.
  - `conditionalEdges[].edges[]` use `{from, to}` **version strings**; risks
    carry `url, name, message, matchingRules`.
  - Example (`channel=stable-4.19&arch=multi`): 118 nodes, 3590 edges,
    67 conditionalEdges; ~273 KB.
- `/api/upgrades_info/channels` and `/versions`: 404. `/v1/graph` and `/graph`
  both exist.
- `/api/upgrades_info/graph-data` is a ~110 KB tar.gz with `channels/*.yaml`;
  `stable*` entries seen: 4.1–4.10, 4.11–4.22, 5.0 (23 channels). Used as the
  channel-prefix expansion source.

## Implementation plan (approach A: package + thin test)

1. Keep `pkg/graphcompare` as the logic package:
   - `graph.go` — `FetchGraph` only (decode into `cincinnati.Graph`); the
     local Graph/Node/Edge/Risk types are deleted.
   - `compare.go` — index, `Compare`, `Diff`/`DiffKind`/`Result`, reworked
     for CVO types (`Node.Version.String()`, `Edge.Origin/Destination`,
     `Node.Image` payload, strip `Conditions` from risk keys).
   - `channels.go` — fetch reference graph-data tar.gz, untar in memory, list
     `channels/*.yaml` basenames, expand bare prefixes.
   - env plumbing (in the test or a small `config.go`): reference/candidate/
     channel/arch/version with the defaults above.
2. `integration_test.go` (package `graphcompare_test`): `TestGraphCompare`.
   Skips unless `CINCINNATI_COMPARE=1`. Fetches reference graph-data when a
   bare channel prefix is present, expands channels × archs, fetches both
   graphs per combo, runs `Compare`, prints a per-combo PASS/FAIL report with
   field-level diffs (capped), fails via `t.Errorf` on any mismatch. Zero
   expanded channels is a hard error; empty-vs-empty combos print `EMPTY` and
   pass; requested versions must be full release versions found in at least
   one graph, else usage error.
3. Unit tests with synthetic fixture graphs in `pkg/graphcompare/testdata/`
   (equal graphs; missing node; extra unconditional edge; missing conditional
   risk; reordered risks/edges must pass; version scoping) — run without
   `CINCINNATI_COMPARE=1` and without network.
4. `go get github.com/openshift/cluster-version-operator@85a631911` (or the
   master pseudo-version current at implementation time), then `go mod tidy`.
5. README/docs for running the tool; commit.

## Run UX

```sh
CINCINNATI_COMPARE=1 go test ./pkg/graphcompare -run TestGraphCompare -v
# env overrides, all optional:
#   CINCINNATI_COMPARE_REFERENCE=https://api.stage.openshift.com
#   CINCINNATI_COMPARE_CANDIDATE=https://api.integration.openshift.com
#   CINCINNATI_COMPARE_CHANNEL=stable        # prefix; or stable-4.19,fast-4.20 …
#   CINCINNATI_COMPARE_ARCH=multi            # or amd64,arm64,…
#   CINCINNATI_COMPARE_VERSION=4.19.2        # empty = all nodes
```

Exit code 1 if any (channel, arch) comparison finds a diff.

## Goals / non-goals

Goals: catch semantic drift (missing/extra updates, payload changes, risk
changes) between STAGE (golden) and INTEGRATION (under test) via `go test`.

Non-goals: performance comparison, metadata comparison, auth, v1 endpoints,
JSON report output, continuous scheduling (this is run on demand / in CI, not
a daemon).

Anti-goals: false confidence from comparing empty-vs-empty graphs silently —
the report notes "both graphs empty" combinations (`EMPTY`, e.g. legacy
channels) even though they pass (user-decided, decision 7). Zero-expansion of
a bare prefix is a hard error (decision 6).

## Constraints

- No auth; public endpoints only.
- Network access only in the gated integration test; unit tests offline.
- Go module `github.com/hongkailiu/test-go`, go 1.26.6.
