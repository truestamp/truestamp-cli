<!--
Copyright (c) 2019-2026 Truestamp, Inc.
SPDX-License-Identifier: Apache-2.0
-->

# Limits and bounds

Defense-in-depth values, none of which should fire under normal
interactive use.

## Server-side

The server's own bounds are in the truestamp-v2 knowledge base
(`kb/internal/console-wiring.md`). The ones the client meets:

| Limit                                   | Value                 | Client behavior                                   |
| --------------------------------------- | --------------------- | ------------------------------------------------- |
| Streams per stream request              | 32 (64 names)         | A larger set is refused with `400`                |
| Concurrent streams per user (fleet-wide) | 5                    | A sixth is refused with `429`; a swap briefly holds two |
| Opening a stream                        | one `:api_json_api` token | Each toggle, watch, team switch, token swap and reopen spends one |
| Ping interval                           | 15 s                  | Keeps the idle timeout from firing                |
| Coalesce window                         | 500 ms                | Bursts render as one row                          |

## Client-side

| Limit                                  | Default              | Where                                           |
| -------------------------------------- | -------------------- | ----------------------------------------------- |
| Line / event data bound                | 1 MiB / 1 MiB        | `internal/sse/parse.go` (`maxLine`, `maxData`)  |
| `Events()` buffer (drop-on-full)       | 256 events           | `sse.Options.BufferSize`                        |
| Remembered event ids (dedupe)          | 1 024                | `sse.Options.SeenIDs`                           |
| Idle timeout (no byte)                 | 45 s                 | `sse.Options.IdleTimeout`                       |
| Reopen attempt bound                   | 15 s                 | `sse.Options.OpenTimeout`                       |
| Reconnect backoff                      | 1, 2, 5, 10, 30s     | `sse.defaultBackoff`                            |
| OAuth refresh poll / lead              | 15 s / 60 s          | `sse.Options.RefreshPoll` / `RefreshLead`       |
| First connect / stream change timeout  | 15 s / 15 s          | `console.connectTimeout` / `streamChangeTimeout` |
| Event waterfall retention              | 24 hours             | `internal/console/monitor.go::eventRetention`   |
| Event waterfall hard cap               | 100 000 events       | `internal/console/monitor.go::eventHardCap`     |
| New Item lifecycle log cap             | 100 transitions      | `internal/console/newitem.go::maxTransitions`   |
| Health probe timeout                   | 5 s                  | `internal/console/healthcheck.go::healthCheckTimeout` |
| Health probe poll cadence              | 1 minute             | `internal/console/healthcheck.go::healthCheckPollInterval` |
| Manual health refresh floor            | 3 s                  | `internal/console/healthcheck.go::healthCheckMinInterval` |

The Connection pane keeps no error log of its own: individual
transport errors go to the file logger, and hard connect failures
render as a single classified diagnostic section.

## Memory profile (steady state)

- Event stream: one open HTTP response, its 4 KB read buffer and the
  1 024 remembered ids, a few hundred KB at most.
- Event waterfall at 10 events/min over 24 h: roughly 14 400 events at
  about 200 B each, so **about 3 MB resident**.
- Worst case at sustained burst rates (very rare): up to the 100 000
  hard cap at about 250 B each, so **about 25 MB resident**.
- Log file: about 10 MB before rotation, capped at about 10 MB current
  plus about 2 MB per gzipped backup times 5, so **about 20 MB on
  disk**.

A days-long session in normal operation uses well under 50 MB total.

