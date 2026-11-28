<!--
Copyright (c) 2019-2026 Truestamp, Inc.
SPDX-License-Identifier: Apache-2.0
-->

# Testing

## Unit + offline tests

```bash
task test          # everything
task precommit     # full gate (fmt + lint + vuln-check + tests + build)
```

`task lint` is itself `go vet` + a `gofmt` check (`fmt-check`) + `staticcheck` + `gosec`.

The event stream client is tested against `httptest` servers on loopback
that write `text/event-stream` (`internal/sse/client_test.go`): the request
(Bearer header, `tenant` header, one `Console-Session` value per client,
`streams` parameter), the welcome, the id
dedupe, reconnect and backoff, the idle timeout and pings, the 401 refresh,
`auth_failed` (dead session, refused credential, `revoked`),
`token_expired`, the refresh before expiry, a stream change that loses
nothing and repeats nothing, a refused change keeping the old stream, and
the reopen refusals. `internal/sse/parse_test.go` holds the parser's cases
(multi-line data, comments, ids, CRLF and CR, the BOM, the bounds) and
`FuzzParse`, whose seeds replay in every run.

The console package drives the same kind of server
(`internal/console/monitor_streams_test.go`, `stream_flows_test.go`): the
Monitor's catalog subscription and toggles (a toggle made without a watch
the server refuses), New Item's create over the JSON:API and its watch
(dropped when the item is deleted), the claims checks before anything is
sent, a team
switch and its refusal, the fall back to the default team, and the event
to message mapping. Its `TestMain` installs a fake API key as the process
credential, sent only to those loopback servers. The package also has
renderer, key, form, health-check and connection-error tests.

Both packages also read the server's own wire, the transcript and refusals
under `internal/sse/testdata/` that truestamp-v2's
`TruestampWeb.EventStreamWireFixtureTest` renders and checks
(`internal/sse/wire_fixture_test.go`, `internal/console/wire_fixture_test.go`;
see [`sse.md`](sse.md#the-servers-wire-as-fixtures)). The files change only
by copying them from truestamp-v2's `test/support/fixtures/`.

Run all of them under the no-network guard, `task test-nonet` (or
`task test-nonet -- go test ./internal/sse/ ./internal/console/...`).

## Live smoke test (gated behind the `smoke` build tag)

```bash
EVENTSURL=http://localhost:4010/api/events \
APIKEY=truestamp_... \
go test -tags=smoke -run TestSmoke ./internal/sse -v
```

`TestSmokeStreamStaysOpen` skips unless both `EVENTSURL` and `APIKEY` are
set. It opens the stream, reopens it for the welcome's whole catalog, and
checks that it stays open past two of the server's pings. No agent runs it
unless the user asks for that run, and then only against the server the
user names.

## Testing by hand with `curl`

The stream is plain HTTP, so `curl -N` follows it:

```bash
curl -N -H "Authorization: Bearer $TRUESTAMP_API_KEY" -H 'Accept: text/event-stream' \
  'http://localhost:4010/api/events?streams=blocks,beacons'
```
