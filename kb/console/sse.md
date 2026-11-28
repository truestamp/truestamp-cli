<!--
Copyright (c) 2019-2026 Truestamp, Inc.
SPDX-License-Identifier: Apache-2.0
-->

# Event stream client (`internal/sse`)

The console's live events arrive on one push-only HTTP response,
`GET {base}/api/events`, in the WHATWG `text/event-stream` format.
`internal/sse` is its client: `net/http` and a line reader, no third-party
library. After the request the client sends nothing. Every write the
console makes (an item, a team) goes over the JSON:API, by the same code
the other commands use.

The stream is an internal transport of `truestamp console`, not a public
API. The server's side is documented in the truestamp-v2 knowledge base
(`kb/internal/console-wiring.md`).

## The request

```text
GET /api/events?streams=blocks,beacons,items.team,items.019d…
Authorization: Bearer <API key or OAuth access token>
Accept: text/event-stream
Console-Session: <32 hex digits, one value per client>
tenant: <team id>            (only when a team is chosen)
```

- **Streams** are the catalog ids of the welcome, plus `items.<id>` for an
  item the New Item pane watches, comma-separated in one `streams`
  parameter. An empty set sends no `streams` parameter: the first stream
  is opened that way, its welcome names the catalog, and the Monitor then
  opens one for the whole catalog.
- **Credential**: the process's `auth.Authorizer`, through the shared HTTP
  client (`internal/httpclient`, with `httpclient.Unbounded` so the
  client's request timeout does not cut the stream) and so through the 401
  retry transport. It is the `Authorization` header, never a URL
  parameter, so nothing in a URL, a log or an error carries a credential.
  An OAuth token must be for the `api` resource and carry `console:read`.
- **Team**: the `tenant` header, the same team selection every JSON:API
  call sends (`internal/jsonapi`).
- **Console**: the `Console-Session` header, 16 random bytes in hex made
  once per `sse.Client`, the same on every stream it opens. The server
  learns that a stream the client closed is gone only when a write to it
  fails, which can take half a minute, or minutes after a sleep or a
  network change, while the client opens a new stream before it closes
  the old one at every change. So the server ends the client's earlier
  streams five seconds after a later one's welcome, with no frame, and
  leaves them out of the five-stream cap. The grace lets the client close
  the old stream itself first, so its end is never read as the loss of
  the current one. The value is no credential: the server keys it by the
  user.

A refusal comes before the stream starts, as an ordinary JSON:API error
document, and the client returns it as a `*jsonapi.APIError`: `400` for a
stream set the server will not open, `401` for a credential it refuses,
`403` for a missing `console:read`, a watch it forbids or a team the user
cannot use (`source.header` is `tenant`), `429` for a rate limit or a sixth
concurrent stream for one user (a console's own earlier streams are not
counted). A `200` that is not `text/event-stream` is
`sse.ErrNotEventStream`. The Connection pane's classifier
(`internal/console/connerror.go`) reads the status of the first and the
sentinel of the second.

## The stream

```text
event: welcome
data: {"scope":{"user_id":…,"team_id":…,"plan":…},"streams":[…],"active":[…],"server_version":"…"}

event: stream
id: item.updated:019d…:2026-11-28T10:15:02.123456Z
data: {"stream":"items.team","kind":"item.updated","at":"…","data":{…}}

: ping
```

- The first event must be `welcome`; anything else, or no welcome before
  the caller's deadline, fails the open.
- `stream` events carry the console's push envelope, `{stream, kind, at,
  data}`, bursts (`<resource>.burst`) included; `internal/console/events`
  projects them unchanged.
- An event's `id` is derived from its record (`<kind>:<record id>:<updated_at>`,
  or `<stream>:burst:<last_at>`). The client remembers the last 1,024 ids
  and drops an event whose id it has seen, so two overlapping streams
  deliver a shared event once. An event without an id is never dropped.
- `: ping` comments arrive every 15 s. The client ends a stream that sends
  no byte for 45 s and reopens it.
- `token_expired` (the OAuth token's or API key's expiry) and `revoked`
  (the credential was revoked) end the stream; see below. A stream whose
  user left its team ends with no frame, like a drop, and its reopen is
  refused naming the `tenant` header (see "Reconnect").
- The parser follows WHATWG with two narrower choices: an id belongs only to
  the event carrying it (nothing is replayed, so no last event id is kept),
  and a named event with no data line is still dispatched. A line or an
  event's data over 1 MiB ends the stream. `retry` is ignored.

## Changing what the stream is open for

`Client.Update(ctx, fn)` opens a stream for `fn(current subscription)` and,
once that stream's welcome has arrived, makes it current and closes the old
one. Until then the old stream keeps delivering, so a planned change loses
no event, and the id dedupe drops what both carried. On a refusal the old
stream and subscription stay as they were and the error is returned.
Updates are serialized, and each `fn` reads the subscription current when it
runs, so concurrent toggles compose.

- **Monitor toggle**: the set with the stream added or removed. The server
  reads every item watch again on each open, so when it refuses the set
  for a watch (a `403` that names no header: the watched item was
  deleted, or can no longer be read), the toggle is made once more without
  the watches and the New Item pane says why its item stopped updating.
  The reply reaches the Monitor whichever pane is active.
- **New Item watch**: `items.<id>` added after the create, removed when
  the pane starts a fresh form or when the item's `item.deleted` arrives.
- **Team switch**: the same set with the new `tenant`; if the server
  refuses the set for a reason other than the team, the switch retries
  without the item watches.

## Reconnect

A stream that ends (EOF, an error, the idle timeout) is reopened for the
current subscription over the fixed backoff `1, 2, 5, 10, 30 s`, the last
repeating. A `429` waits at least its `Retry-After`. Nothing is replayed:
events sent while the stream was down are not seen. A refusal waiting will
not change (any other `4xx`) stops reconnecting with `refused`. The console
then falls back to the default team when the refusal names the `tenant`
header (the membership was lost); reopens the stream without its item
watches when it is a `403` that names no header and the set holds one (a
watched item was deleted, or can no longer be read), and the New Item pane
says why its item stopped updating; and otherwise shows the diagnostic.

## OAuth lifetime

- About 60 s before the access token's expiry (polled every 15 s) the
  client refreshes the token and reopens the stream with it, the new one
  opened before the old one closes, so a long session sees no outage.
- A `401` to an OAuth token is answered by one forced refresh and a second
  request. In production the shared client's 401 retry transport has
  usually done that already; the client's own refresh also tells a dead
  session (`auth.ErrSessionExpired`) from a refused token.
- `token_expired` (the safety net, for a machine asleep past the expiry):
  for an OAuth token, `token_refreshing`, a forced refresh, then the
  reconnect path; for an API key past its `expires_at`, the reconnect path
  alone, whose `401` ends it as `unauthorized`.
- A dead session, a `401` on a reopen, or `revoked` sends `auth_failed`
  and stops. An API key is never refreshed; a `401` to one is final.

## The server's wire, as fixtures

`internal/sse/testdata/` holds what the server sends, copied byte for byte
from truestamp-v2's `test/support/fixtures/`, where
`TruestampWeb.EventStreamWireFixtureTest` renders the files with the
server's own frame functions and refusals and fails when the wire changes:

- `events_stream.sse`: a welcome, two stream events, a burst, a ping and
  `revoked`;
- `events_refusals/<status>_<name>.http`: each refusal the client tells
  apart, as an HTTP response (status line, `content-type`,
  `www-authenticate`, `retry-after`, body), the error's random `id` and a
  rate limit's wait fixed.

Each JSON text is held with its members sorted, since the wire fixes no
member order. `internal/sse/wire_fixture_test.go` reads them through the
parser and the client (what a reopen refused with each one ends in), and
`internal/console/wire_fixture_test.go` through the console's welcome
decoder, event projection, New Item watch and connect-failure classifier.
A change to the wire is made in truestamp-v2 first, then the files are
copied here.

## Synthetic events

`Client.Events()` carries the server's `stream` events and these, which the
server never sends:

| Constant                 | Name               | When |
| ------------------------ | ------------------ | ---- |
| `sse.ReconnectingEvent`  | `reconnecting`     | Before each reopen attempt, with `{attempt, next_attempt_at}`. |
| `sse.ReconnectedEvent`   | `rejoined`         | Once a stream that ended is open again, before its events, with its welcome. |
| `sse.TokenRefreshEvent`  | `token_refreshing` | On `token_expired` to an OAuth token, while it is refreshed. |
| `sse.AuthFailedEvent`    | `auth_failed`      | With `{reason}`: `session_expired`, `unauthorized` or `revoked`. Reconnecting stops. |
| `sse.RefusedEvent`       | `refused`          | A reopen refused for a reason waiting will not change; `Err` is the `*jsonapi.APIError`. Reconnecting stops. |

`stream` events are dropped (and logged) when the consumer is 256 behind,
so a slow consumer never stalls the reader and with it the idle timer;
synthetic events wait for room.

## Header clock

The console has no clock stream. The header shows the local clock
corrected by the offset of the `Date` header of the last stream opened
(`Client.ClockOffset`), good to about half a second, and nothing until a
stream has opened.

## What it does NOT do

- No replay (`Last-Event-ID`), and no in-band anything: the stream set,
  the team and the token change only by opening a new stream.
- No backoff jitter. The schedule is a fixed table.
- No subscription persistence across CLI restarts. Each launch opens the
  whole catalog.
