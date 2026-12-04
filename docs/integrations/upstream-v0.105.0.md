# Upstream v0.105.0 integration

This branch merges the stable Charm release v0.105.0
(commit `b4d24ca9f82ed347d2cb09c00ccc68e078b7d928`, annotated tag object
`fc23187b52e47cfd373922cf79c1f9cbffe23235`) into fork base
`0361b4f9c82d35925535b9cb810ff29e7877724e`, preserving both parents.
Before the merge the release was 802 commits ahead and the fork 96 commits ahead.

The public `plugin` API, custom hooks/OTLP, search provider, session adapters,
headless `serve`/ACP, transport authentication and modern Claude support remain.
Plugin subagents now use upstream model/tool construction and job ownership.
Catwalk v3 and Fantasy v0.48.3 are the release dependencies. The companion
crush-modules change removes its obsolete custom Fantasy replacement only after
GPT-6 Astra serialization and streaming fixtures pass against upstream Fantasy.
Local Crush replacement paths remain unchanged; test workspaces are temporary.

## Security and separate operator policy

Upstream shell wrapper inspection, git external-program hardening, and
session/owner-scoped background jobs are retained unchanged. Normal and yolo
permission modes have upstream semantics; `serve` uses yolo, which skips prompts
but still denies dangerous commands. No operator command-policy feature is
implemented here. The focused command-policy PR must be rebased/integrated and
its full tests rerun before deploying the two changes together.

In supervised agent containers the operator cap is a read-only projected
ConfigMap startup snapshot, not workspace `crush.json` authority. When combining
the policy, upstream configurable command permissions and sysadmin mode must
never override that frozen cap. Root and writable binaries mean command policy
is not an OS-wide sandbox; the network firewall remains the actual network
boundary. Do not enable security-testing HTTP merely by merging this sync.

## Validation

- `go build ./...` and credential-isolated `go test ./...` passed.
- Credential-isolated `go test -race ./...` passed.
- Compatible golangci-lint and log-capitalization checks passed.
- Plain `go vet ./...` reports the inherited upstream value-receiver lock-copy
  warning in `internal/csync/maps.go:166`; its documented schema interface requires
  a value receiver. Do not suppress or misrepresent this result.
- All plugin modules passed unit tests and vet; race testing found ACP event
  channel closure and periodic scheduler publication races, fixed in the
  companion modules PR.
- Both Linux arm64 and amd64 distributions built with CGO disabled inside
  `golang:1.27.4`, with the same replacement layout as the agents Dockerfile.
- Linux plugin enumeration, mock GPT-6 Astra streaming/distro tests, tagged
  OTLP/ACP tests, and an actual `serve` ACP `/agents` handshake passed.
- External paid providers/collectors were not required or validated. No agents
  Dockerfile deployment pins are changed.

Developer AWS credentials and global git credential helpers influence tests;
validation removes provider credentials, uses an isolated HOME, and disables
system git config without changing the developer's git configuration.
