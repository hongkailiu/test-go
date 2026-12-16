# test-go

## graphcompare

`pkg/graphcompare` is a `go test`-based tool that checks that the
reimplemented Cincinnati ("go-v2") on INTEGRATION serves the same update
graph as STAGE (the golden reference), semantically, node by node. It fetches
`/api/upgrades_info/graph` from both instances for each (channel, arch)
combination and compares them. It is run on demand and is not wired into CI.

### Run

```sh
CINCINNATI_COMPARE=1 go test ./pkg/graphcompare -run TestGraphCompare -v
```

Without `CINCINNATI_COMPARE=1` the live test is skipped. The unit tests in the
package run offline and need no network.

### Environment variables

All are optional.

| Variable | Default | Meaning |
| --- | --- | --- |
| `CINCINNATI_COMPARE_REFERENCE` | `https://api.stage.openshift.com` | Golden instance. |
| `CINCINNATI_COMPARE_CANDIDATE` | `https://api.integration.openshift.com` | Instance under test. |
| `CINCINNATI_COMPARE_CHANNEL` | `stable` | Comma-separated channels. A token without `-` (e.g. `stable`) is a prefix, expanded through the reference instance's graph-data to every matching channel. A token with `-` (e.g. `stable-4.19`) is used literally. |
| `CINCINNATI_COMPARE_ARCH` | `multi` | Comma-separated architectures, e.g. `amd64,arm64,multi`. |
| `CINCINNATI_COMPARE_VERSION` | empty (all nodes) | Comma-separated full release versions (e.g. `4.19.2`), matched exactly. |

Example:

```sh
CINCINNATI_COMPARE=1 CINCINNATI_COMPARE_CHANNEL=stable-4.19 \
  CINCINNATI_COMPARE_ARCH=multi go test ./pkg/graphcompare -run TestGraphCompare -v
```

### Reading the output

Each (channel, arch) combination prints one result:

- `PASS (N nodes compared)`: both graphs agree on every compared node.
- `FAIL (N nodes compared, M diffs)`: followed by one line per diff. The
  comparison is strict and symmetric, so any difference in either direction
  fails. At most 50 diffs are listed per combination, then `+N more`.
- `EMPTY (both graphs empty)`: neither instance returned any nodes for the
  combination (e.g. legacy `stable-4.1`..`stable-4.10`, or a mistyped literal
  channel). It counts as a pass but is flagged so it is not mistaken for a
  real match.

### Exit code

Exit code 1 (a failed `go test`) if any combination has a diff, a fetch fails,
or a graph is malformed. `EMPTY` combinations do not affect the exit code.
Usage errors also fail the run: an invalid `CINCINNATI_COMPARE_VERSION`, a
prefix that expands to zero channels, or a requested version that is absent
from every combination. A version missing from only some combinations just
skips those combinations, with a note.

### More

Design decisions (what is and is not compared, channel expansion, version
scoping, and so on) are in [docs/graphcompare.md](docs/graphcompare.md).
