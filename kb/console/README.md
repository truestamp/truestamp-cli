<!--
Copyright (c) 2019-2026 Truestamp, Inc.
SPDX-License-Identifier: Apache-2.0
-->

# `truestamp console`: interactive TUI architecture

The `truestamp console` subcommand opens an interactive Bubble Tea
TUI that follows one long-lived, authenticated, push-only event stream
from the Truestamp backend (`GET /api/events`, `text/event-stream`). It's
the live counterpart to the JSON:API: instead of polling, the console
opens the stream for a set of streams and watches events flow in real
time. Every write (an item, a team) goes over the JSON:API.

This document covers the **client** side: how the TUI is structured,
what the event stream client guarantees, where logs go, and what the
limits are. The stream is an internal transport of the console, not a
public API; the server-side reference lives in the truestamp-v2
knowledge base
([`kb/internal/console-wiring.md`](https://github.com/truestamp/truestamp-v2/blob/main/kb/internal/console-wiring.md)),
backed by `lib/truestamp_web/channels/console_{streams,projector}.ex`.


## Documents in this directory

| Document | Covers | Read it when |
| -------- | ------ | ------------ |
| [panes.md](panes.md) | Command surface, the four panes, key bindings, client-side coalescing, reconnection UX | Touching `internal/console` |
| [sse.md](sse.md) | The event stream client: the request, stream changes without loss, reconnect, OAuth lifetime, sentinel events | Touching `internal/sse` |
| [logging.md](logging.md) | Log destinations per platform, defaults, what gets logged, runtime inspection | Touching `internal/logging` |
| [limits.md](limits.md) | Server-side and client-side bounds, steady-state memory profile | Changing retention, caps, or buffers |
| [testing.md](testing.md) | Unit + offline tests, `smoke`-tagged live tests, testing by hand with `curl -N` | Adding or debugging console tests |

## Anatomy

```
cmd/console.go                       Cobra registration; first-run team picker;
                                     passes auth.Default() as Options.Authorizer,
                                     appConfig.EventsURL and
                                     console.DefaultHealthTargets(...)
internal/console/                    The TUI
  app.go                             Bubble Tea root model, pane enum + switching, quit
                                     confirmation, the first connect (configured team,
                                     falling back to the default team when refused),
                                     reconnect bookkeeping, header/footer render
  monitor.go                         Monitor pane: stream toggles (each a new stream set)
                                     + waterfall + detail panel
  newitem.go                         New Item pane: two-mode huh form, items.CreateItemCtx
                                     over the JSON:API, then the items.<id> watch +
                                     lifecycle card
  team.go                            Teams pane: membership table, set-active (reopens the
                                     stream for the team), access-loss banner
  teamcreate.go                      Create-team modal driven from the Teams pane
  connection.go                      Connection pane: scope, push counts, reconnects,
                                     external-service health table, log path, and the
                                     classified connect-failure diagnostic
  healthcheck.go                     Health-probe targets, HEAD-then-GET prober, poll cadence
  connerror.go                       Failure classifier: a refusal by its HTTP status, a
                                     transport failure by net's error text; a dead session
                                     or a refused credential routes to "re-authenticate"
  scope.go                           activeScope: the shared "what team am I on" state
  messages.go                        tea.Msg types + waitForPush bridge from the stream
                                     client's events
  keys/keys.go                       Every keybinding, one struct per pane (help.KeyMap impls)
  events/events.go                   Stream push -> Row projection, compact kind, burst/outage rows
  chrome/                            Header (tabs, team label, status pill, clock), footer
                                     (bubbles/help), page layout, theme
internal/auth/                       OAuth 2.1 client + Authorizer abstraction (see kb/authentication.md)
internal/sse/                        Event stream client (standard library only)
  client.go                          Open, swap (new stream before the old closes), id
                                     dedupe, idle timeout, reconnect, OAuth refresh before
                                     expiry, sentinel events
  parse.go                           text/event-stream line reader
  smoke_test.go                      Opt-in live-server test (build tag: smoke)
internal/redact/redact.go            Single redaction source (api_key, Bearer, OAuth tokens/code/verifier)
internal/logging/logging.go          slog + lumberjack file logger (redacts via internal/redact)
```

The truestamp-v2 knowledge base is authoritative for everything that
flows on the stream (catalog, events, burst shape). Whenever the wire
shape changes, that repo changes first; this document trails.

## Extension points

The architecture has deliberate hooks for future growth without
touching the wire shape:

- **New stream id**. Add to `ConsoleStreams.@base_streams` (server),
  the streams every signed-in scope may open, plus the
  `pubsub_topics/2` mapping. Client picks it up automatically
  from the welcome and renders any matching `<resource>.*`
  events using the existing color scheme.
- **New burst-eligible stream**. Already universal: every stream
  flows through the coalescer. The first-event-immediate rule means
  bursts only emerge when input rate genuinely warrants them. No
  config change needed.
- **New pane**. Add a `*.go` file in `internal/console/`, register it
  in `app.go`'s pane enum, bump `numPanes`, extend `pane.title()` and
  the `Update`/`View` switches, add a `KeyMap` in
  `internal/console/keys/`, and route any pushes it cares about via
  its `handlePush` method. The stream client doesn't need to know
  about new panes.
- **New write**. A JSON:API route the server already has, called with
  `internal/jsonapi` from a tea.Cmd; the stream carries no writes.

## See also

- **Console server wiring (internal reference)**:
  [truestamp-v2/kb/internal/console-wiring.md](https://github.com/truestamp/truestamp-v2/blob/main/kb/internal/console-wiring.md)
- **Server PubSub patterns**:
  [truestamp-v2/kb/internal/pubsub-architecture.md](https://github.com/truestamp/truestamp-v2/blob/main/kb/internal/pubsub-architecture.md)
- **Item ownership / authorization**:
  [truestamp-v2/kb/items/ownership-vs-authorship.md](https://github.com/truestamp/truestamp-v2/blob/main/kb/items/ownership-vs-authorship.md)
