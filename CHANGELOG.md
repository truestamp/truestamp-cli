<!--
Copyright (c) 2019-2026 Truestamp, Inc.
SPDX-License-Identifier: Apache-2.0
-->

# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.22.0] - 2026-12-22

### Changed

- **`items update --to-team` is replaced by `items move`.** The server
  moves an item only through its own action and route, `PATCH
  /items/:id/move`, and `PATCH /items/:id` no longer accepts `team_id`, so
  `items update` sets visibility and tags only and `--to-team` is an
  unknown flag there. `truestamp items move <id-code-or-hash> --to-team
  <team-id>` moves an item you own to another team you can write in. The
  request runs in the destination team: `--to-team` is its tenant and its
  `team_id`. A UUIDv7 id is sent as it is; an item code or an `item_hash`
  is first read in the team in scope (the root `--team`, or the default
  team), where the server looks it up, and a 404 there says to pass
  `--team` with the team the item is in now or to name the item by its
  UUIDv7 id. A refusal for the item's or the teams' state prints the
  server's reason and code and says nothing was moved; under `--json` it
  is the new failure code `item_move_refused`, with the server's code as
  `server_code` and `retryable` true only for `item_move_conflict`.
- **Dependencies and tools bumped.** bubbletea 2.4.1, go-keyring 0.2.9
  (its macOS backend now refuses a keychain write that `security -i`
  would split), golang.org/x/crypto 0.62.0 and golang.org/x/{mod,sync,
  sys,term}. Tools: GoReleaser 2.20.6 (three advisories about secrets in
  its logs, one of them fine-grained GitHub tokens like the one the
  release uses), cosign 3.1.7, syft 1.58.0, Task 3.55.0, govulncheck
  1.11.0 and shellcheck 0.12.0. Workflows: `jdx/mise-action` v5.6.2 and
  `github/codeql-action` v4.39.7 (GHSA-r4rr-x8p7-qv2x). pflag stays at
  1.0.10: 1.1.0 is still its latest release, and spf13/pflag#454 is
  open; #544 is fixed but not released.

### Fixed

- `teams list` shows your own role in shared teams.

### Security

- **Go toolchain bumped to 1.27.5.** Go 1.27.4 carried four standard
  library vulnerabilities this binary reaches: GO-2026-7049, GO-2026-7051
  and GO-2026-7052 in `net/http` and GO-2026-7038 in `encoding/json`, all
  fixed in 1.27.5.

## [0.21.0] - 2026-12-10

### Changed

- **`verify` refuses a proof or keyring holding -0 or a Unicode
  noncharacter.** The proof specification, synced at
  truestamp-verification `e2088a5a`, adds both to the parsing rules of
  SPEC.md section 10.1. A number whose nearest double is -0 (`-0`,
  `-0.0`, `-1e-400`) is now `malformed_json (number)`, since RFC 8785
  writes it as `0` and JCS of it would not read back as the value. A
  string or member name holding a noncharacter (U+FDD0 to U+FDEF, or
  U+FFFE or U+FFFF of any plane), raw or escaped, is the new
  `malformed_json (noncharacter)`. `jcs`, `hash --jcs` and `items create`
  read their input the same way and refuse the same values, with a hint
  saying what to write instead. `01`, `-01` and `00` stay
  `malformed_json (syntax)`. The CLI passes all 586 conformance cases,
  among them the 6 new `parse-number-negative_zero*`,
  `parse-number-negative_underflow` and `parse-noncharacter*` cases.
- **JCS is the standard library's canonicalizer.** `jcs`, `hash --jcs`,
  `verify` and every hash the CLI takes over JCS now canonicalize with
  Go's `encoding/json/jsontext` (`Value.Canonicalize`, RFC 8785). The
  CLI's own member sort and string escaping are gone, and so is the
  `gowebpki/jcs` dependency. The output is byte for byte what it was. The
  strict reader still reads every text first, so the values
  `Value.Canonicalize` would round or copy through are still refused.

## [0.20.2] - 2026-12-01

### Changed

- **`verify` accepts a third constructions text, now the current one.**
  The proof specification, synced at truestamp-verification `ee445d5c`,
  adds the text
  `032062aec02be55f4fdf00a6fe9d07c4dbef8dcf472f13981220f85549b159f5`,
  whose `checks` row says a Merkle walk starts from a computed hash and
  walks with the carried leaf index, tree size and path. Proofs issued
  under the drand text,
  `cc0cc252b89ae7bceb9c8a69b42544b828e4f0171ffe2868641d1e0e09bef377`,
  and under the genesis text,
  `c0d70826d7501d5089184d1947bad3dcc33c3172269d425f16fc0025ed07df49`,
  keep verifying, in full or by reference. The CLI passes all 580
  conformance cases, among them 24 new `sameness-text_cc0cc252-*` and
  `sameness-reference_cc0cc252-*` cases, which cover every sound proof,
  drand ones included.

## [0.20.1] - 2026-11-30

### Fixed

- **`verify` accepts proofs issued under the earlier constructions
  text again.** v0.20.0 compiled the specification at a commit that had
  replaced the September constructions text, digest
  `c0d70826d7501d5089184d1947bad3dcc33c3172269d425f16fc0025ed07df49`,
  with the current one,
  `cc0cc252b89ae7bceb9c8a69b42544b828e4f0171ffe2868641d1e0e09bef377`,
  instead of adding it, so it rejected every proof Truestamp issued
  before drand, whether it carried that text in full or by reference,
  with `construction_mismatch` at SHAPE. The specification now keeps
  every text it has issued under `spec/constructions/` (SPEC.md sections
  7.2 and 7.3), and the CLI, synced to truestamp-verification
  `9a3fb66e`, accepts both texts again. It passes all 556 conformance
  cases, among them the 16 new `sameness-text_c0d70826-*` and
  `sameness-reference_c0d70826-*` cases, each of which verifies exactly
  as its sound proof does.

## [0.20.0] - 2026-11-30

### Added

- **`verify` checks drand entropy.** The proof specification now names
  drand as a fourth entropy source, with the proof type `entropy_drand`,
  and the CLI checks it by the signature method of SPEC.md section 6.5:
  DERIVE verifies each drand round's BLS12-381 signature against the
  public key of the chain the run pins (quicknet for `prod`, `dev` and
  `staging`, quicknet-t for `test`), with drand's own Go library
  (`github.com/drand/kyber` and `github.com/drand/kyber-bls12381`, pure
  Go), and refuses every non-canonical encoding, the identity, x at or
  above p and a point outside G1 itself before the pairing. A round that
  verifies gives its round time, computed from the pinned chain, as a
  candidate for the submitted-after edge, basis `drand_round_signed`,
  offline too. No drand relay is read, and no option selects one. The
  chain pins are compiled in from `spec/drand-chains.json` and pass the
  load checks of section 6.5, their chain hashes recomputed, at every
  run's CONFIGURATION; a pin that failed one would be
  `configuration_error`. A failing signature is the new reason code
  `drand_signature_invalid`. The CLI passes all 540 conformance cases of
  the synced specification under the signature method, comparing each
  case's `expected`, never its `expected_read`.
- **drand wherever the service serves it.** The Truestamp service now
  captures drand rounds as entropy observations and serves their proofs,
  so `proofs get --type` takes `entropy_drand`, and `entropy list` and
  `entropy latest` take `--source entropy_drand`. An observation's card
  shows a drand round's `round` and `signature` and links its
  `/entropy/<id>` and `/verify/entropy_drand/<id>` pages. The console's
  Monitor lists the server's `entropy.drand` stream, whose rows read
  `entropy.drand` and `entropy.drand.burst`.

### Fixed

- **The console's Connection pane counts pushes by kind.** It counted
  every push under the stream's own event name, so the pane showed one
  row, `stream`, with the total. Each push is now counted under the kind
  its Monitor row shows (`block.finalized`, `entropy.stellar`,
  `commitment.burst`, and so on), and the section is titled "Push counts
  by kind". A push the Monitor cannot read is not counted.

## [0.19.0] - 2026-11-29

### Changed

- **Breaking: `truestamp console` follows the event stream.** The console
  no longer opens a WebSocket. Live events arrive on one push-only HTTP
  response, `GET /api/events` (`text/event-stream`), with the credential
  in the `Authorization` header as on every other request, never in a URL;
  every write goes over the JSON:API. New Item creates its item with the
  code `truestamp items create` uses (`POST /api/json/items`, after the
  same strict-reader and number-length checks), then follows it on its
  own stream. A stream toggle, an item watch and a team switch each open a
  new stream for the new set, which replaces the old one only once it is
  open, so the change loses no event and repeats none. An OAuth token is
  refreshed and the stream reopened with it shortly before the token
  expires, and the server ends the stream of a revoked credential. The
  header clock is the local clock corrected by the server's `Date` header.
  This needs a Truestamp server that serves `/api/events`: an older
  console cannot connect to it, and this console cannot connect to an
  older server. Every other command is unaffected.

- **Dependencies and tools bumped.** bubbletea 2.2.0, with
  `charmbracelet/x/ansi` 0.12.0. Tools: cosign 3.1.6, which signs the
  release. Workflows: `jdx/mise-action` v5.3.0. pflag stays at 1.0.10:
  1.1.0 is still its latest release, and both issues that keep it out,
  spf13/pflag#544 and #454, are open.

### Removed

- **`truestamp console --ws-url`.** The event stream's URL is
  `<base_url>/api/events`, derived from `--base-url` like every other
  service URL; there is no flag that points it elsewhere. `config show
  --json` reports `events_url` in place of `websocket_url`.
- **The `console:write` OAuth scope.** `truestamp auth login` asks for
  `api:read api:write console:read`: the console writes over the JSON:API,
  under `api:write`, and the server no longer has the scope. A session
  signed in before this change may need `truestamp auth login` again.
- **The WebSocket client** (`internal/wschannel`) and its dependency,
  `github.com/coder/websocket`, with the `task test-chaos` and `task
  fuzz-codec` tasks; `task fuzz-sse` fuzzes the event stream parser.

### Fixed

- **ctrl+c at the console's first-run team picker quits.** It used to
  skip the picker and open the console. The picker's last option, Skip,
  now leaves the server's personal-team fallback in place and writes
  nothing to `config.toml`, the opt-out Esc was documented to give but
  never did. A picker that fails to run, in the console or in `teams
  use`, is reported as an error instead of taken as a cancel.
- **get.truestamp.com names the license as Apache-2.0.** The installer
  page still listed MIT, a line the 0.14.0 relicense missed; `LICENSE` has
  been the Apache License 2.0 since that release.

## [0.18.0] - 2026-11-23

### Changed

- **Breaking: a failure under `--json` is one object on stdout.** Every
  command run with `--json` that fails now prints exactly one object on
  stdout, `{"code", "message"}`, plus `"http_status"` when an HTTP refusal
  caused it, and nothing else on stderr (a warning about an unknown
  config.toml key aside); it used to print text on stderr and nothing on
  stdout. The message is redacted as log lines are. `code` is one of a closed set that the new
  `schema get error-codes` document lists (`not_authenticated`,
  `credential_rejected`, `team_not_accessible`, `forbidden`, `not_found`,
  `rate_limited`, `no_team_configured`, `malformed_json`, `invalid_usage`,
  `command_failed` and others). Two existing shapes move to it, which
  breaks a script that read them: `items create`'s refusals used `"error"`
  for the code (`{"error": "claims_refused", ...}`), and now carry `"code"`
  (keeping `claims_reasons`, `other_errors` and `retryable`); `teams create`
  used `"error"` for the message and `"code"` for the code, and its
  `create_failed` and `unauthenticated` codes are gone, replaced by the
  shared ones (`credential_rejected`, `not_authenticated`, ...). `auth
  status` keeps its record, `verify` keeps SPEC.md's report and bare
  rejection, and `--silent` still prints nothing. A script doing
  `x=$(truestamp ... --json)` must check the exit code, since stdout now
  carries the failure object too.

- **A rejected credential says so.** A `401` on a request that carried a
  credential used to print `Not authenticated` with the advice to set
  `TRUESTAMP_API_KEY`, which the holder had just done; `teams` had wording
  of its own, `items create` printed a bare `HTTP 401` line, and `proofs
  get` printed `Proof request refused` or, for a UUIDv7 given with no
  `--type`, told you to pass `--type`. Every group now prints `Credential
  rejected` (the banner `auth status` uses)
  with a hint that names the API key or the OAuth session. `Not
  authenticated` is kept for no credential at all.

- **A refused team is named.** When the server refuses the team in scope
  (a stale `team` in config.toml, or a `--team` you are not a member of),
  `items`, `blocks`, `beacons`, `entropy`, `proofs get` and `items create`
  used to say you do not have access to "that item" (or block, ...). They
  now say the server refused team `<id>`, and how to list or change your
  teams. A `403` that refuses the record itself, such as an update your
  role does not allow, still names the record.

- **`items get` says whether a committed item's proof is ready.** The
  State row of a committed item used to say its proof follows once the
  block is committed to a public chain, even when it already was. The
  card now reads the block's state: a block committed to a public chain
  names the `proofs get` command that fetches the proof, a finalized
  block keeps the old wording, and with no block in the response (an
  update's card) the row says only what is always true. `items get --json`
  is unchanged.

- **Breaking: `base_url` must be https, or plain http to a loopback
  host.** The API key, an OAuth token and the console WebSocket all go to
  `base_url`, so a plain `http://` origin sent them unencrypted. A
  `base_url` (from config.toml, `TRUESTAMP_BASE_URL` or `--base-url`) of
  `http://` to a host other than `localhost`, a name under `.localhost`,
  `127.0.0.0/8` or `::1` is now refused at start, exit 1, with a message
  saying why; so is any scheme but `http` and `https` (`ws://`, `wss://`,
  `ftp://` were accepted and then failed at request time). A remote dev
  server reached over plain http needs https now, for example through
  `tailscale serve`. A bad `base_url` in the file also stops `config show`
  and `config edit`; `--base-url https://...` or `TRUESTAMP_BASE_URL`
  overrides the file for that run. An OAuth session stored for a plain
  http remote origin is no longer reachable; sign in again over https.
  `console --ws-url` is held to the same rule: `wss://`, or `ws://` to a
  loopback host.

- **Breaking: an invalid log level is an error.** `--log-level`,
  `TRUESTAMP_LOGGING_LEVEL` and `[logging] level` must be `debug`, `info`,
  `warn` (or `warning`) or `error`, in any case; anything else used to log
  at `info` without a word and now stops every command with exit 1, as a
  bad `http_timeout` does. `--log-level info` overrides a bad value in the
  file, `config edit` included.

- **`truestamp completion <unknown>` exits 1.** It printed the completion
  help and exited 0, unlike every other group, which says `unknown
  command` and exits 1. A bare `truestamp completion` still prints its
  help and exits 0.

### Fixed

- **`auth status --team` with a team you cannot use** reported
  `credential_rejected` for a valid credential, because the credential
  check sent the team and the server refused it first. The check now sends
  no team, and the run reports `team_not_accessible` with the HTTP status,
  the reason the help always documented. `auth login` with a stale team
  configured no longer loses the "Signed in as" identity for the same
  reason.

- **Unknown keys in config.toml are reported.** A key the configuration
  file sets that no setting reads, such as a renamed or retired one
  (`verify.skip_external`, which once meant `offline`, `verify.silent`,
  `verify.json`, `verify.keyring`) or a typo, used to be dropped without a
  word, so an old file kept loading while doing something other than its
  author meant. Each such key now prints `warning: <file>: unknown config
  key "<key>" has no effect` on stderr; the command still runs, stdout and
  `--json` output are unchanged, and `--silent` prints nothing. So is an
  upper-case spelling such as `BASE_URL` or `[VERIFY]`, which the
  lowercase default shadows. Only the file is checked, not environment
  variables.

- **`hash --list` honours `--json` and `--silent`.** It printed the text
  table whatever was asked; `--json` now prints the same
  `{"algorithms": [...]}` document as `schema get algorithms --json`, and
  `--silent` prints nothing.

- **`convert keyid` reads a padded base64url key**, and an unpadded
  standard base64 key holding `+` or `/`. Auto-detection chose the
  alphabet by length alone, so a 44-character padded base64url key went to
  the standard decoder and was refused for its `-` and `_`, and a
  43-character standard key to the base64url decoder. A 43- or
  44-character key is now read as base64url when it holds `-` or `_`, and
  as standard base64 otherwise; one mixing both alphabets is still
  refused.

- **`schema get commands` lists the root's `--version` (`-v`) flag**, as
  `truestamp --help` shows it. Cobra adds that flag only to the command it
  runs, so the schema's root node had none.

- **Help text:** `convert id --to-zone` named its default twice; `auth
  status --help` left `rate_limited` out of its reason identifiers (so did
  EXAMPLES.md); `keys --help` claimed to be the only group that needs no
  credential; `verify --help`'s `--base-url` row now reads as a sentence;
  `items create --timestamp`'s usage starts with a capital, like its
  siblings; and `beacons`, `blocks`, `items create` and `proofs get` say
  "Requires authentication: run ..." instead of joining the clauses with a
  comma.

## [0.17.0] - 2026-11-21

### Added

- **Every item has an item code.** An item code is 16 characters, such as
  `WX495M26THGQBJ68` (SPEC.md section 3.9): a short name for the item,
  written from the leftmost 75 bits of its `item_hash` and a check symbol.
  `items get`, `items update` and `proofs get` take an item by its code as
  well as by its UUIDv7 id or its whole `item_hash`; `items list` has a
  CODE column; the `items create`, `items get`, `items update`,
  `proofs get` and console cards show it; and an item's Details and Verify
  URLs use it (`/items/<CODE>`, `/verify/item/<CODE>`). `verify` and
  `inspect` print it beside the whole `item_hash` they recompute, `verify`
  in text only and `inspect --json` as `item_code`, and
  `schema get item-code` lists everywhere it appears. A code is a name,
  never a check: two equal codes show only that two `item_hash` values
  begin with the same 75 bits.

- **`proofs get --constructions full|reference|none`** chooses how the
  proof carries the constructions text (SPEC.md section 7.2): the text
  itself (the default), its URL, which names its SHA-256, or neither. Each
  mode is its own signed document, and the verdict never depends on it.

- **`proofs get` checks the served proof is of the item asked for.**
  Before anything is written, an item proof's record must carry the UUIDv7
  given, or the `item_hash` recomputed from its record must give the code
  given or be the whole `item_hash` given. Otherwise the run refuses with
  "the server returned a proof for a different item" and writes nothing.

- **`schema get reason-codes`** publishes the 36 reason codes of SPEC.md
  section 12.1, each with its step and status, and `schema get exit-codes`
  gives `verify`'s codes 0 to 8 apart from every other command's and from
  `upgrade --check --exit-code`'s.

- **`items create` shows what the server committed.** The card and
  `--json` carry `claims_jcs`, the claims in canonical form exactly as the
  server keeps them, and `claims_hash`, the hash computed over them,
  beside `item_hash` and `item_code`. A claims refusal prints each rule
  broken with its code and its JSON pointer into the claims, in text and
  under `--json`.

- **Blocks carry their height.** `blocks list` lists by height, highest
  first, with HEIGHT as its first column, and the `blocks get`,
  `blocks latest` and `blocks genesis` cards have a Height row.

### Changed

- **Output that changed shape.**
  - **`verify` text:** the subject id is captioned with its provenance,
    "declared by the signer, not attributed to Truestamp" or "recorded by
    Truestamp, not confirmed in this run" (SPEC.md sections 3.7 and 11.5).
  - **`keys list`:** a table headed `SEQ`, `KEY ID`, `PUBLIC KEY` and
    `ACTIVE` (yes or no).
  - **`beacons list`:** an empty list says "No beacons.", as the other
    lists do.
  - **`teams create --json`:** writes the team as `teams get` does,
    `inserted_at` and `role` included, plus `active`.
  - **`teams list --silent`:** exits 0 for an empty list, as the other
    modes do.
  - **`config show`:** the keyring row is labelled "Keys keyring", the
    keyring `keys` reads, which `verify` uses only with an explicit
    `--base-url`.
  - **`schema get commands`:** lists the closed value sets of
    `--environment`, `--visibility`, `--ownership-model`, `--from` and
    `--extract`, and no longer lists `--help` on one command.

- **JSON is read and written with Go's `encoding/json/v2`.** BREAKING for
  scripts that read `--json` output byte for byte or test for `null`.
  - **Responses:** a response from the Truestamp API, the console
    WebSocket or GitHub that names a member twice or holds invalid UTF-8 is
    now refused with an error. Before, it was read as Go's older
    `encoding/json` reads it: the last of the two names, and U+FFFD in
    place of the bad bytes. Field names match exactly.
  - **`--json` output:** an empty list is `[]` where it was `null`, `<`,
    `>` and `&` are written as themselves rather than as `\u003c`-style
    escapes, and a map's members stay in name order.
  - **Input:** a tag, team name or other text containing invalid UTF-8 is
    refused before anything is sent, where it was sent with U+FFFD in place
    of the bad bytes.
  - **Errors:** a response that does not decode is reported in the new
    library's words.
  - **Unchanged:** proofs, keyrings and the Stellar, Bitcoin and NIST
    answers `verify` reads still go through the CLI's own strict reader and
    canonical form, never a JSON library, so no verification result
    changes. `verify --json` is byte-for-byte what it was.

- **`truestamp verify` is a verifier of SPEC.md, held to its conformance
  vectors.** BREAKING for scripts that read the earlier report or its exit
  codes. A proof is one JSON document, the `{proof, signature}` envelope
  of SPEC.md's `version` 1, and `verify` makes the steps of SPEC.md
  section 10.2: online by default, reading Truestamp's keyring, the
  Stellar and Bitcoin commitments and the entropy sources, and with
  `--offline` reading nothing, each check that needs a read a skip. A run
  ends in a bare rejection or a report labelled `verified`,
  `internally-consistent`, `supplied-keyring`, `unattributed` or `failed`,
  `--json` writes it exactly as SPEC.md section 10.5 gives it, and the
  exit code is SPEC.md section 12.2's, 0 to 8: only 0 says that Truestamp
  signed the proof and that its submission window is established. The CLI
  passes every case of the conformance vectors at the spec commit
  `testdata/verification/SOURCE` names, and the conformance test logs that
  commit and the SHA-256 of `testdata/verification/MANIFEST.sha256`. The
  keys built into the CLI, the compiled pin of SPEC.md section 8.3, are
  Truestamp's production key alone (key id `77e51f02`): `verify --offline`
  under prod binds that key in a production proof that carries it, a
  production proof carrying any other key fails KEY_BINDING with
  `key_binding_failed` (exit 3), and a keyring file holding a key of a
  non-production environment, Truestamp's staging key `0df0ebbb` among
  them, is refused under prod as a `configuration_error` (exit 8).

- **`verify --remote` sends the file as it is.** It posts the file's bytes
  to the service's raw verify route and prints the label of the service's
  report on stderr, beside this run's report. The service's verdict never
  changes the report, `--json` or the exit code, and the request waits for
  the larger of `--http-timeout` and 75 seconds.

- **`proofs get` writes the proof exactly as served.** The bytes the raw
  proof route answers with go to stdout, to `-o`'s path or, under
  `--to-file`, to `<CODE>.proof.json` for an item and
  `<uuidv7>.proof.json` for every other subject, with nothing re-indented
  and no line feed added. Each refusal to serve a proof is explained, and
  the ones that clear on their own say so.

- **`inspect` reads a proof as `verify` does, and verifies nothing.** It
  runs the verifier's reader, envelope check and SHAPE, and prints every
  member the proof carries by its value class (SPEC.md section 3.7): a
  checked value beside the value recomputed from the proof, recorded
  values and every time only under "Declared by the signer (not attributed
  to Truestamp)", the claims as member names, and every value whole. It
  also prints `proof_hash` and the signer's key id. A file it refuses is
  reported with the verifier's bare rejection or SHAPE's row.

- **Nothing is trimmed from an id.** Item ids are UUIDv7s, like every
  other Truestamp id. No command trims an id argument; a UUIDv7 or an
  `item_hash` is read in either case, an item code as SPEC.md section 3.9
  lets it be typed (any case, `I` and `L` as `1`, `O` as `0`, one space,
  hyphen or underscore between its groups of four) and sent in its one
  spelling, and a UUID's 32-hex, braced and `urn:` forms are refused
  before any request.
  `proofs get` resolves a bare UUIDv7 against the server, items included,
  and refuses a block's id, which is verifiable as a block and as a
  beacon, rather than guess. `items update` sends its change by the UUIDv7
  only: a code or an `item_hash` is first read with one GET and checked.

- **`convert id` reads a UUIDv7 only.** It prints the time Truestamp
  recorded in the id, a recorded time and never a proven one. `--type`
  takes `auto` or `uuid7`, an item code is refused as carrying no time,
  and from a pipe exactly one line ending is stripped.

- **`items create` sends claims exactly as given.** A claims file or
  claims on stdin goes byte for byte, read first only to refuse a text no
  verifier reads alike, and the claim flags are refused beside it. Claims
  built from flags are written as typed: nothing is trimmed, lowercased or
  filled in, so a bare `--data-hash` sends no `hash_type`, and the server
  refuses the half pair. `--data-hash` and `--hash-type` are refused
  beside a hashed file, which supplies both. `--timestamp` is checked
  against the service's grammar and sent verbatim, and a number longer
  than 1,024 characters is refused before sending, since the service reads
  no request holding one. Every other claims rule is the server's. The
  console's New Item pane sends its claims the same way, with no hash type
  chosen until one is picked.

- **`items list --pending`** keeps the items still on their way into a
  block, those created or processing.

- **Entropy observations are shown as the server keeps them.** An
  observation is not signed, so `entropy get` and `entropy latest` show no
  Signing Key row, and their `--json` carries no `signature`,
  `signing_key_id`, `metadata` or `metadata_hash`. A Network row is shown
  when the observation has a network.

- **The console names each commitment by its level.** A
  `commitment.created` row is `commitment.item`, `commitment.observation`
  or `commitment.block`, a burst on the blocks stream is
  `commitment.block.burst`, and the detail panel leads with the subject
  kind, the tree kind and the chain.

- **A committed item's card says what comes next.** The card and
  `items list --committed`'s help say a committed item is in a block and
  its proof follows once the block is committed to a public chain, and the
  Not yet committed hint shows only for an item still waiting for its
  block.

- **Dependencies and tools bumped.** bubbletea 2.1.2, lipgloss 2.1.1,
  bubbles 2.2.2, koanf 2.4.1, gowebpki/jcs 1.0.2 (only its
  unchanged number formatter is used; its parser now refuses the malformed
  texts it once rewrote, which the strict reader already refused), and
  `golang.org/x/{crypto,mod,oauth2,sys,term}`. Tools: GoReleaser 2.20.3,
  cosign 3.1.4, syft 1.57.2, Task 3.54.0, gosec 2.30.0, govulncheck
  1.10.0, caddy 2.11.9 and websocat 1.14.2. Workflows: `jdx/mise-action`
  v5.2.10, `actions/upload-artifact` v7.0.2 and `github/codeql-action`
  v4.39.4, each pinned SHA checked against the tag it claims. pflag stays
  at 1.0.10, the line cobra 1.10.2 is built on: 1.1.0 has an open
  regression that reports an out-of-range number flag as not a number
  (spf13/pflag#544).

### Removed

- **The earlier proof layout and the earlier `verify` report.** A document
  that is not exactly the SPEC.md envelope is refused as
  `invalid_envelope` ("This file is not a Truestamp proof."), whatever it
  resembles. The report's PASSED and FAILED verdict, its groups,
  categories and counts, and its `steps` JSON are gone.

- **`verify --skip-signatures` and `verify --type`.** Each is an unknown
  flag, exit 1. No option skips the signature, and the type is read only
  from the proof's signed `type`.

- **CBOR.** `verify` and `inspect` read JSON only, refuse a binary-encoded
  proof as not JSON (`malformed_json`) from a file or from stdin, and
  offer only `.json` in the file picker.

- **`proofs convert` and `convert merkle`.** Each is an unknown command,
  exit 1.

- **`proofs get --witnesses` and `--format`**, with the compact and
  partial downloads, their file-name suffixes and `schema get witnesses`.
  An item proof carries the record of every witness its item names.

- **ULID item ids.** No command reads a ULID, and `convert id` has no
  `ulid` type.

- **`schema get subject-types`.** A proof type is its name, with no
  number.

### Security

- **Go toolchain bumped to 1.27.4.** Go 1.26.8 carried ten standard
  library vulnerabilities this binary reaches: GO-2026-6809, distrusting
  compromised intermediate certificates in `crypto/x509` (fixed in
  1.26.10), and nine fixed in 1.26.9 (GO-2026-6617, GO-2026-6613,
  GO-2026-6612, GO-2026-6611, GO-2026-6610, GO-2026-6605 and GO-2026-6603
  in `net/http`, GO-2026-6608 in `net/textproto` and GO-2026-6607 in
  `crypto/tls`). Go 1.27.3 carried GO-2026-6859 in `net/http`, fixed in
  1.27.4. staticcheck moves to 2026.2.2, the release that reads Go 1.27's
  packages.
- **The console ignores an implausible terminal resize report.**
  bubbletea 2.1.1 fixed GHSA-qc58-pfg9-7pph, a terminal size query a
  hostile terminal could abuse.
- **A release is built by the pinned GoReleaser, in a job that restores
  no cache.** The publish step ran `goreleaser-action` at `version:
  latest`, not the GoReleaser `.tool-versions` pins and the dry run in the
  same job tests; it now runs the pinned one, 2.20.3, which fixes
  GHSA-9422-8p9m-393x, GHSA-7qv4-9g3j-wvq8, GHSA-rjp9-h7gp-wr7q,
  GHSA-gvxm-cvj4-qwvp and GHSA-qx28-5g8c-9fw6. The job no longer restores
  the mise cache, as mise-action advises for a job that publishes, so no
  file another workflow cached reaches a release.
- **An OAuth session's access token is no longer sent to GitHub.** Since
  0.9.0, with an OAuth session signed in and a stale `GITHUB_TOKEN` set,
  GitHub's 401 to the upgrade check (the passive notice or `truestamp
  upgrade`) made the shared 401 retry refresh the session, spending a
  refresh rotation, and send the request again to api.github.com carrying
  the Truestamp access token. The retry now runs only for a request whose
  `Authorization` value the session set, so a 401 from any other service
  is returned as it is.

### Fixed

- **`verify` and `inspect` can no longer be made to print a forged line.**
  A member name the document chooses was printed as-is. A proof could add
  a member named `x`, a newline, then `Verdict:      verified`, and a
  failed `verify` would show a second, forged verdict line; an ESC
  sequence could retitle or clear the terminal. Every part, message and
  value the text shows from the document now writes control characters,
  line separators and invisible or directional code points as `\uXXXX`.

- **A sign-in session the CLI cannot save is reported, and one it saved
  is never hidden.**
  - **Reported:** after refreshing an OAuth session the CLI saves the
    rotated refresh token. When neither the keychain nor the 0600 file took
    it, the error was dropped. The server then revoked the session on the
    next command, which only said it had expired. The command still goes
    on, but it now warns on stderr that the next command will need
    `truestamp auth login`; the console warns once its view has closed.
  - **Never hidden:** when the keychain refused the save but the file took
    it, the keychain's older copy still won the next read. Now the newer
    session wins, and the older keychain copy is removed.
  - **Never refreshed twice:** two truestamp processes refreshing one
    sign-in at the same moment (the console and another command, or
    commands run in parallel just after the daily expiry) both presented
    the same refresh token, and the server revoked the session for both.
    A refresh now takes a lock shared by every truestamp process for the
    server, and reads the saved session again first: when another process
    has already refreshed, it uses that session, so an already-used token
    is never sent. The lock is taken only to refresh, waits at most 30
    seconds, and is skipped rather than allowed to fail or hang a command.

- **`hash` on stdin larger than 64 MiB gave a wrong digest with exit 0.**
  It hashed only the first 64 MiB + 1 octets. Stdin is now streamed whole,
  as a file is, and matches `sha256sum` / `shasum`.

- **`upgrade` safety.**
  - **A failed install left no binary:** the running binary had been moved
    to its `.bak` name. It is now put back, and the error says so.
  - **`--exit-code` without `--check` ran a real upgrade:** in a script it
    replaced the binary unasked. It is now refused.
  - **`--no-verify` skipped a required signature check:** it is now refused
    while `TRUESTAMP_REQUIRE_COSIGN=1` requires that check.

- **`auth logout --api-key` removes the stored key.** Its own boolean
  `--api-key` was read as a key, so it said "nothing is stored to clear"
  and left the key in `config.toml`.

- **An explicit flag beats the ambient setting.**
  - **`--json` and `--silent`:** a `silent` or `json` set in `config.toml`
    or the environment made the opposite explicit flag fail with "mutually
    exclusive", on the pipeline primitives too. Both on the command line
    are still refused.
  - **`beacons --hash-only`:** it was refused under an ambient `json` or
    `silent`, naming a flag the user never passed.

- **`--silent` is silent everywhere.**
  - **`items create --silent`:** it printed its card on success.
  - **On failure:** `decode`, `jcs`, `convert`, `keys list` and `schema
    get` still printed their error. Under `--silent` no command now prints
    anything, and the exit code is unchanged.

- **`items list --pending` asks the server.** It filtered each page after
  the fetch, so an empty page hid its `More:` cursor, `--count` counted
  every item, and `--max` could walk one row at a time.

- **`teams use --clear` clears the team `config.toml` names.** A `--team ""`
  hid that team, so nothing was cleared. It now also says when `--team` or
  `TRUESTAMP_TEAM` still names a team for the runs that set it.

- **`hash --style bsd` escapes names as `shasum --tag` does.** A backslash
  or a newline in a file name is escaped, with a leading backslash on the
  line.

- **Inputs are refused, not dropped or changed.**
  - **Extra arguments:** `encode`, `decode`, `jcs` and `convert time|id|keyid`
    refuse a second positional argument.
  - **Values that are no value:** an empty `--visibility` is refused, and
    `--to-team` must be a team's UUIDv7 id.
  - **A team name given twice:** `teams create` refuses one given both as
    the positional and as `--name`.
  - **Exact comparison:** `proofs get --type` and `entropy --source` compare
    exactly, with no case folding or trimming.
  - **A missing id or proof:** `proofs get` with no id, and `inspect` with
    no input, exit 1 with nothing on stdout.

- **Smaller fixes.**
  - **Download errors:** an HTML error page is named, not printed, and any
    other body is redacted.
  - **`Retry-After`:** a huge value no longer overflows into an immediate
    retry.
  - **Upgrade checksums:** a `checksums.txt` line in `sha256sum -b` form
    (`<hex> *<name>`) is read.
  - **`--version`:** it prints the whole commit hash and no longer adds
    `-dirty` to a version Go already ends `+dirty`.

- **An API error names the member it is about.** When the server ties an
  error to a member, the message now ends with it, as in
  `HTTP 400: length must be less than or equal to 32 (at /data/attributes/tags)`,
  where it said only `HTTP 400: length must be less than or equal to 32`.

- **`items update --tags ""` clears an item's tags.** It sent
  `"tags": null`, which the server refused (`HTTP 400: is required`), since
  its tags attribute is a list that is never null. It now sends
  `"tags": []`.

- **An upgrade check that cannot reach GitHub no longer slows every
  command.** When the passive upgrade notice could not reach GitHub
  (offline, rate limited, packets dropped, or the releases unreachable),
  nothing was cached, so once the 24-hour cache expired every
  interactive command made the request again and waited the full
  500 ms. The attempt is now recorded before it is made, keeping the
  latest version an earlier check found, so it counts for the 24 hours
  however it ends, and a check that fails ends the wait at once.

- **`convert keyid` now gives the key id proofs carry.** It derived a
  key's id under the prefix 0x51, a value no proof or keyring holds. It
  now derives the key id of SPEC.md section 3.3, the hex of the first 4
  bytes of SHA-256(0x60 || the key's 32 bytes), so the id it prints for a
  proof's signer equals the `signing_key_id` that proof gives it and the
  `key_id` the keyring lists for that key.

## [0.16.1] - 2026-09-18

### Changed

- **The rate-limit documentation follows the server's token-bucket
  budgets.** After 0.16.0 shipped, the API's per-caller budget became a
  token bucket (120 requests, refilling at 120 per minute), each API
  surface gained a per-address guard of 1,000 requests per minute checked
  before authentication, and proof generation and verification gained
  per-account limits (300 and 30 per minute, with a fleet-wide ceiling of
  120 per minute on verifications that contact the public chains). The
  CLI's handling needed no change: it already reads `meta.retry_after_ms`
  on the header-less action-level refusals those produce. `README.md`
  §Rate limits, `kb/architecture.md`, `kb/authentication.md` and the code
  comments now describe the budgets as they are, and the jitter's
  rationale is stated for the guard, the one limiter that is still
  aligned to the clock minute.

## [0.16.0] - 2026-09-17

### Changed

- **Rate-limit refusals follow the API's new contract, and are retried
  once.** Every Truestamp surface now refuses an over-limit request with
  HTTP 429, the error code `rate_limited`, the wait in
  `meta.retry_after_ms` and the applicable limit in `meta.limit`, with a
  `Retry-After` header on refusals from the per-surface request-rate limit.
  The CLI reads the header, else `meta.retry_after_ms`, else a two-second
  default, waits that long plus up to two seconds of random jitter (the
  server's windows are aligned to the clock minute, so every refused
  client is told the same second, and the API docs ask clients not to
  retry on exactly that second) and repeats the request once (never when
  `retry_after_ms` is `null`, which means the request can never be
  admitted, and not when the wait is over a minute), printing "Rate limited
  by the API, retrying in Ns." to a terminal's stderr while it waits. A
  refusal that survives the retry is reported as
  `rate limited (retry after Ns, limit L): <detail>` on every command,
  including `proofs get`, `verify --remote` and `auth status`, which used
  to render it as a generic API error, an unresolvable id, or an unexpected
  response. The OAuth token and revocation endpoints get the same one
  retry, keyed on the 429 status and `Retry-After` rather than the body's
  `error` value; a rate-limited token refresh is reported as a rate limit,
  not as an expired session, so the holder waits instead of signing in
  again. Third-party sources (Horizon, Blockstream, the NIST beacon,
  GitHub) are untouched: their 429s still grade as `skip` or a failed
  upgrade check. The retired `rate_limit_exceeded` / `per_ms` /
  `retry_after` and `temporarily_unavailable` shapes were never handled by
  this CLI, so nothing is dropped; the test fixtures now use the published
  shapes. `README.md` §Rate limits documents the behaviour and the server's
  defaults at the time of writing, as defaults and not as guarantees.

## [0.15.0] - 2026-09-07

### Changed

- **Hashes and ids are rendered whole, everywhere.** `entropy list` and
  `blocks list` truncated their hash column to eight hex characters, an
  ellipsis and eight more, through a shared `truncateHash` helper. A listing
  exists to be copied, pasted, grepped and piped, and an abbreviated hash
  serves none of those; the abbreviation was also silent, so a reader could
  not tell a truncated hash from a short one. Both render the full value now
  and the helper is deleted. `beacons list` already did this correctly.
  `cmd/list_full_values_test.go` is the regression gate, and the rule is
  recorded in `kb/architecture.md`.

- **Trailing guidance moved to stderr, and only prints to a terminal.**
  BREAKING for anyone parsing text output. The `More:` / `Back:` cursor
  lines and the page-clamp note previously went to stdout unconditionally,
  so `More: --after <cursor>` landed in every pipe and every redirect. The
  whole guidance block — those lines plus the `Hint:` tips — now goes to
  stderr, and is suppressed entirely when stdout is not a terminal.
  `truestamp entropy list | wc -l` counts rows; `... > f` writes a file the
  next command can read. `--json` is unaffected: `next_cursor` and
  `prev_cursor` are, as before, the machine-readable way to page.

- **Guidance is legible in both light and dark terminals.** Every hint
  rendered through a style that compounded a low-contrast foreground with
  the ANSI faint attribute. Measured against each Catppuccin flavour's base,
  the old colour was 3.36:1 on dark and 2.30:1 on light — below the WCAG AA
  floor on dark and failing outright on light, before the faint attribute
  dimmed it further. The new hint colour is 9.26:1 and 5.53:1 and does not
  set the faint attribute. Empty-state text ("No blocks.") moved with it,
  since that line is a command's entire output.

- **Guidance lines share one indent.** The cursor lines inset four spaces
  and the tips two, so a listing's footer stepped in and out under the
  table. Everything insets two now, and a single blank line separates the
  block from the content above it.

- **`entropy list`, `blocks list` and `items list` have more useful tips.**
  The entropy tip named `proofs get <id>`, but observation ids are UUIDv7,
  which costs the server a round trip to resolve; it now names
  `--type entropy_<source>`, which the listing's own SOURCE column supplies,
  as the beacons tip already did. `blocks list` and `items list` had no tip
  and now point at their `get` and proof commands.

### Developer experience

- **Issue templates refreshed, and a pull request template added.** The bug
  form's "Affected subcommand" dropdown still listed `create`, `download`
  and `beacon`, none of which survived the noun-first reorganization, and
  was missing nine groups that now exist; it is removed rather than updated,
  since the exact-command field already carries the subcommand and cannot go
  stale. The separate install-method and operating-system dropdowns are gone
  too, both redundant with the `truestamp version` output the form already
  asks for: the bug form is five fields where it was ten. A new issue
  chooser links the private security advisory form (`SECURITY.md` says not
  to file security issues publicly, but nothing in the UI said so), the
  feedback board, the roadmap and the support page.

- **GitHub Actions pinned versions bumped** across `ci.yml`, `codeql.yml`
  and `release.yml`: `jdx/mise-action` to v4.3.0,
  `actions/attest-build-provenance` to v4.2.2, and both `github/codeql-action`
  entry points to a newer v4. Every pinned SHA was verified against the
  upstream tag it claims.

## [0.14.0] - 2026-09-07

### Changed

- **Relicensed from MIT to Apache License 2.0.** `LICENSE` now carries the
  canonical Apache-2.0 text verbatim (SHA-256
  `cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30`), and the
  `SPDX-License-Identifier` in all 263 header-carrying files moved from `MIT`
  to `Apache-2.0`. The copyright line is unchanged. Apache-2.0 adds what MIT
  leaves unsaid: an express patent grant with defensive termination, so a
  patent suit over this code terminates the plaintiff's own license; an
  explicit statement that the license conveys no trademark rights; and section
  4(b)'s requirement that modified files be marked as changed, which for a
  verifier matters more than housekeeping — a silently altered verifier that
  reports `pass` is the failure mode with the worst consequences. All
  dependencies are permissive (MIT, BSD, ISC, Apache-2.0), so nothing in the
  graph constrains the choice.

  **Releases through `v0.13.0` were published under MIT and remain MIT.**
  Those grants are perpetual and are not affected by this change; the new
  terms apply from the next release forward.

  No `NOTICE` file is added. Apache-2.0 section 4(d) obligations attach only
  to a work that has one, and no dependency linked into the shipped binary
  requires an attribution notice — the single dependency carrying a `NOTICE`
  (`gopkg.in/yaml.v3`) is test-only and absent from `go list -deps
  ./cmd/truestamp`.

- **`truestamp --help` names the license.** The copyright banner gained a
  `Licensed under the Apache License, Version 2.0.` line, so the terms are
  visible from the binary rather than only from the repository. The banner
  also dropped `All rights reserved.` — a Buenos Aires Convention formality
  that has been legally inert for decades and reads as a contradiction beside
  an open license. Removed from `README.md` and the `get.truestamp.com`
  landing page for the same reason.

- **Per-file SPDX headers extended to project documentation.** Only
  `kb/proof-bundle-format.md` and `kb/verification-steps.md` carried one;
  every root-level and `kb/` document now does, along with `docs/index.html`
  (placed after the doctype, since a comment ahead of it triggers quirks
  mode). Data fixtures, golden files, machine-managed files (`go.mod`,
  `go.sum`), and `docs/CNAME` remain bare, as does
  `internal/config/defaults/config.toml`: the 0.8.0 notes recorded a header
  on that file propagating into user configs written by `truestamp config
  init`, and treated that as intended. The header was never actually present
  in any released tag, and the propagation is not wanted — a user's own
  config file should carry no license or copyright text. The file stays plain
  config and the stale policy is withdrawn.

### Added

- **`proofs get` explains why a proof could not be generated.** The server
  gained two things the CLI now surfaces: `subject_not_recomputable`, which is
  terminal — the subject's stored data no longer reproduces the hash committed
  at submission, so retrying cannot help — reported with `meta.drifted`
  (`claims`, `metadata`, or `claims and metadata`); and `meta.failed_steps` on
  `generation_failed`, the failing verifier step messages, printed so the cause
  is named instead of bisected. `no_external_commitments` and
  `subject_not_ready` are labelled transient — the server's retryable set is
  closed at those two, and a code the CLI does not recognise gets no invented
  advice in either direction. The distinction that matters is whether waiting
  helps, and nothing in the wire format said so before. The Truestamp code is
  read from `meta.code`; the JSON:API `code` member is the generic `"invalid"`
  on every one of these, and the retry verdict is derived from the code alone
  so that rewording the server's human-readable `detail` cannot change it.

- **`truestamp config edit`** opens the config file in effect in `$VISUAL`,
  else `$EDITOR`, else a platform default. The value may carry arguments, so
  `EDITOR="code -w"` works. The file must already exist — `config init`
  remains the one command that writes the documented defaults — and the
  command refuses without a terminal rather than launching `vi` against a
  pipe and blocking forever. This makes `edit` a third write verb: it is not
  a synonym of `update`, which sets named fields from flags, and it is
  confined to files the CLI owns. See R3 in `kb/command-tree.md`.

- **`proofs get --type` is now optional.** A ULID is unambiguously an item, but
  blocks, beacons and entropy observations all use UUIDv7, so nothing
  client-side can tell them apart — the one place id-shape dispatch cannot work.
  A bare UUIDv7 is now resolved against `POST /utilities/resolve-id` at the cost
  of one round trip. Passing `--type` skips that call, and is required when an
  id is verifiable as more than one subject type (a block is also verifiable as
  a beacon), which is refused rather than guessed: a block signature does not
  verify as a beacon signature. The resolution only decides which proof to
  *request*; the bundle is still verified against its own signed type.
- **`items list`, `items get` and `items update`.** `internal/items` held only
  `CreateItem`; the reads are new. `list` pages by keyset cursor (`--limit`,
  `--after`, `--max`, `--count`) and filters on commitment state (`--committed`,
  `--pending`), because "can I get a proof for this yet" is the question most
  often asked of the list. Every request names `inserted_at`, `updated_at` and
  `expires_at` in `fields[item]` explicitly: they are absent from the resource's
  JSON:API default fields, so omitting them returns empty values with no error.
  Lists are newest first, and `List` re-sends `sort` with every page so
  pagination stays consistent.
- **`truestamp blocks`**, a read-only group over Truestamp's block chain:
  `list`, `get <uuid|hash>`, `latest` (the head block) and `genesis`. A block is
  the full signed record — Merkle root, state, signature, key id, chain links —
  where a beacon is its four-field public projection. `blocks latest` and
  `beacons latest` answer different questions: only finalized blocks project as
  beacons, and the head is routinely not yet finalized.
- **`truestamp entropy`**, a read-only group over the entropy observations
  Truestamp witnesses: `list` (`--source`, `--limit`), `get <uuid|hash>` and
  `latest` (`--source`). An observation is a public random value captured from
  the NIST Randomness Beacon, a Stellar ledger close or a Bitcoin block, the
  witness that opens an item's submitted-after edge, and a proof subject in its
  own right. This is the discovery path the three `entropy_*` subject types
  lacked: `proofs get --type entropy_*` took ids nothing in the tree surfaced.
  `get` by hash traces the value under an item's `subject.metadata.witnesses`
  back to the observation it came from. The source vocabulary is the wire names,
  the same words `proofs get --type` takes; the card and the list drop the
  `entropy_` prefix for display. The three id validators shared by
  beacons, blocks and entropy moved to one package, `internal/ids`.
- **Every keyset-paged list pages the same way** (kb/command-tree.md R14).
  `items list`, `blocks list`, `beacons list` and `entropy list` carry `--limit` (page size),
  `--after <cursor>` and `--before <cursor>` (continue where a page stopped,
  forward or back toward the start: the `More: --after …` and `Back: --before …`
  hints, or `next_cursor` and `prev_cursor` in `--json`), `--oldest-first` (start
  at the beginning instead of the newest row), `--max N` (follow cursors in the
  chosen direction until N rows have been fetched) and `--count` (the server's
  total). Their `--json` is one envelope,
  `{"<noun>": [...], "next_cursor": "...", "prev_cursor": "...", "total": N}`. There is deliberately
  no `--all`: the tables behind these lists grow by the minute, so following
  pages costs a cap you wrote down. `beacons list` joined the others once the
  server gave `/api/json/beacons` keyset paging; its `--json`, a bare array in
  v0.13.0, is now the same envelope. Every collection clamps a page above 250
  rows to 250 (Ash's default `max_page_size`) rather than refusing it; the
  listing says so when a page follows, `--json` adds `"page_limit"` whenever
  the server used a smaller page than asked for, and `--max` walks past it.
- **`proofs get` refusals read like the rest of the CLI.** A `/proof/generate`
  refusal is a banner (`Proof not available yet`, `Proof cannot be generated`),
  the server's detail, what to do next (`This clears on its own: try again
  shortly.` or `This will not clear on its own.`) and the code to quote, instead
  of `API error (HTTP 400, …)` followed by a `Retry:` label.
- **An empty input is reported as empty.** `verify`, `inspect` and
  `proofs convert` fed zero bytes, the usual result of a pipe whose left-hand
  command failed, say so instead of grading the empty input as a malformed
  bundle (`REJECTED: not_a_json_object`).
- **`truestamp keys`**, a read-only group over the published signing keyring:
  `list`, `get <kid>` and `current`. The only group that needs no credential.
- **`truestamp schema`**, a read-only introspection namespace.
  `schema get commands` walks the live cobra tree and emits every path, flag,
  type, default, shorthand, inherited marker and closed value set as JSON — the
  one call that answers "what can this CLI do, and with which flags" without
  parsing help text. Also `algorithms`, `subject-types`, `witnesses` and
  `exit-codes`. Generated from the tree and the in-code registries, never from a
  hand-maintained copy, so it cannot drift from the binary printing it.
- **`schema get` renders text by default and JSON with `--json`**, like every
  other command; `--json` stays universal rather than this being an exception to
  remember. Both renderings come from one registry and neither contains
  hand-written prose: the exit-code meanings were previously written out twice
  and had already drifted, and are now one slice whose codes are the constants
  that produce them.
- **Shell completion for closed flag values.** `truestamp verify --type <TAB>`
  previously returned nothing; it now offers the six subject types, and the same
  applies to `--algorithm`, `--encoding`, `--style`, `--format`, `--to`,
  `--witnesses` and `--log-level`. Completion and `schema get commands` read one
  registry, so they cannot disagree about what a flag accepts.

### Changed

- **`--limit` is bounded on one side only.** The CLI refuses `--limit 0`
  locally, the one bound the server's OpenAPI document states
  (`page.limit`, `"minimum": 1`), and forwards everything else. The
  `MaxLimit = 100` constant in `internal/items` and `internal/blocks` was
  removed: the string `"maximum"` does not appear anywhere in that document,
  so the number was unbacked — and it was also wrong, since the JSON:API
  resources serve far more than 100 (`blocks list --limit 250` returns 250).
  Only `beacons` caps at 100, and it names its own cap when it refuses.

- **`truestamp help <unknown-topic>` exits 1.** Cobra's built-in help prints
  "Unknown help topic", dumps the root help and exits 0, which tells a script
  the topic was found. A leftover word after a group is reported too, so
  `truestamp help convert proof` names what is wrong instead of printing
  `convert`'s help.

- **`inspect` no longer reports `type_code`.** The bundle does not carry it: it
  carries the type *name*, in both JSON and CBOR, and the server never returns
  the number. The code exists only inside the signature preimage and is reachable
  only through the frozen registry, so reporting it was `inspect` asserting
  something the bundle does not say. `schema get subject-types` has the mapping.
  The derived key id stays, labelled as derived: it is a pure function of a value
  the bundle carries, so any holder can recompute it.
- **`--silent` and `--json` are now CLI-wide settings, not verify's.** They move
  out of the `[verify]` config section to the top level of `config.toml`, and
  their environment variables change from `TRUESTAMP_VERIFY_SILENT` /
  `TRUESTAMP_VERIFY_JSON` to **`TRUESTAMP_SILENT` / `TRUESTAMP_JSON`**. This is a
  **breaking configuration change with no shim**: an existing `[verify] silent`
  or `[verify] json` key, and the old environment variables, are now ignored
  silently, because koanf does not error on unrecognized keys. Update your
  `config.toml` and any CI environment that set them.

  Every record-rendering command carries the pair: `version`, `config show`,
  `config path` and `auth status` gained it. `auth status --json` reports a
  stable `reason` identifier (`not_authenticated`, `credential_rejected`,
  `team_not_accessible`, …) rather than an English sentence, and its `ok`
  field agrees with the exit code; `config path --json | jq -r .path` captures
  the bare path where the styled form puts a label on stdout. The two flags
  are mutually exclusive on every command, enforced once in `config.Load`
  rather than per command: `verify` checked this already, no other command
  did, and a command added later cannot now forget to. The keys are global
  rather than scoped under `[verify]` because `internal/config` resolves a
  flag name to a config key globally; see
  [`kb/command-tree.md`](kb/command-tree.md) R10.

- **`items update --to-team` moves an item between teams**, deliberately not the
  root `--team`. That flag says which tenant scopes the request, and letting one
  word mean both made `items update <id> --team ""` — an ordinary way to scope a
  request against staging — silently mean "move this item to team ''". One word,
  one meaning (R13).
- **The command tree is reorganized around plural resource nouns, as a clean
  break with no aliases.** `beacon` → `beacons`, `team` → `teams`,
  `create` → `items create`, `download` → `proofs get`,
  `convert proof` → `proofs convert`, `beacon by-hash` folded into
  `beacons get` (the id shapes are disjoint), `team show` split into
  `teams get <id>` and `teams current`, and `team set` / `team unset` into
  `teams use [id]` / `teams use --clear`. **Nothing aliases the old names.**
- **A bare group prints help instead of running something.** `truestamp beacon`
  used to run `latest` while `truestamp team` ran `list`: two nouns, two
  defaults, two kinds of answer, and no rule for the next noun. A group is now a
  namespace, and — because `list` needs a credential — asking "what can I do
  here?" works on a machine that has never signed in. An unknown subcommand is
  now an error rather than a silent fall-through to the group's own help with
  exit 0.
- **Root help is grouped** under Verify a proof / Truestamp resources / Local
  tools / Setup / Other, instead of one alphabetical wall of 18 commands.
- **`items create --hash` is renamed `--data-hash`.** `--hash` meant the hash of
  *your* data here and the hash you *expect* on `verify`: one word, two roles.
  The server-side claims field is still `hash` and is unchanged.
- **`upgrade --no-verify` is no longer hidden.** It skips the cosign signature
  check even when cosign is installed (the SHA-256 checksum is still enforced)
  and was present in the binary but absent from `--help` and every document.
  A flag that weakens verification is either visible or absent.
- **`teams create --set` is renamed `--use`.** `set` is a retired verb (R3), and
  the flag does exactly what `teams use` does with the new team's id, so it
  takes that verb's name.
- **`beacons list --hash-only` is removed.** It existed only to be rejected with
  an error message; a flag that exists to fail is a trap.
- **`proofs get` (then still `download`) writes the bundle to stdout by
  default.** It always wrote a conventionally-named file into the working
  directory, which made `truestamp proofs get <id> | truestamp verify --offline`
  impossible without a temp file, in a CLI whose documentation is built on
  pipelines. The R10 payload
  triad now applies: no flag → stdout, `-o/--out <path>` → that path,
  `--to-file` → the conventional auto-name. `-o/--out` and `--to-file` are
  mutually exclusive, the receipt card moves to **stderr** so stdout stays
  pipeable, and writing CBOR to a terminal is refused rather than garbling the
  session. **This changes the default behavior**: scripts relying on the file
  appearing in the cwd must add `--to-file`.
- **`-o/--output` on `proofs get` is renamed `-o/--out`.** A local `--output`
  would shadow any inherited output flag, so `--output json` could silently
  write a file literally named `json`.
- **Redirected output no longer contains ANSI escape sequences.**
  `truestamp auth status > file` wrote 32 chunks of raw terminal escapes into
  that file, and `--no-color` made no difference to it. lipgloss has no global
  "never emit ANSI" switch: `Style.Render` always embeds escapes and they are
  stripped at write time by a colour-profile writer. `lipgloss.Println` is one,
  which is why some output was already clean, but `fmt.Fprintln(w,
  style.Render(...))` writes straight to the destination and kept them.
  `internal/ui` now provides `Fprint` / `Fprintln` / `Fprintf`, and every write
  to a final output destination goes through them.
- **`upgrade --check` no longer overloads the exit status by default.** It exits
  `0` whatever it finds; the answer is the line it prints. Exit 1 conventionally
  means "the command failed", and a check that successfully found an upgrade has
  not failed. Pass the new **`--exit-code`** to restore the encoded form
  (1 upgrade available, 2 network error, 3 pre-release) for `grep -q`-style
  scripts.
- **The two `verify` flag aliases are removed.** `--hash` (of `--expected-hash`)
  and `--skip-external` (of `--offline`) no longer exist; passing either is now
  an `unknown flag` error. The reorganization is a clean break for commands, and
  flags do not get an exemption from it: one word, one meaning, binary-wide
  ([`kb/command-tree.md`](kb/command-tree.md) R13).
- **The `verify.skip_external` config key is renamed `verify.offline`**, so the
  key matches the only flag that sets it. Its environment variable changes from
  `TRUESTAMP_VERIFY_SKIP_EXTERNAL` to **`TRUESTAMP_VERIFY_OFFLINE`**. As above,
  the retired key is ignored silently rather than warned about.
- **Go module dependencies refreshed across the board.** Direct bumps:
  `bubbles` v2.1.1 → v2.2.1, `bubbletea` v2.0.8 → v2.0.9, `lipgloss`
  v2.0.5 → v2.0.6, `fxamacker/cbor` v2.9.2 → v2.9.3, `gofrs/uuid`
  v5.4.0 → v5.5.1, `koanf` v2.3.5 → v2.3.6 with its `toml`, `confmap`,
  `env` and `posflag` providers, `x/crypto` v0.54.0 → v0.56.0, and
  `x/mod` v0.38.0 → v0.40.0; notable indirects `charmbracelet/ultraviolet`,
  `x/ansi` v0.11.8, `go-runewidth` v0.0.29, `go-colorful` v1.4.1,
  `koanf/maps` v0.1.3 and `xo/terminfo` v1.0.0. Every upstream changelog
  was read before taking the bump. **No source changes were required and
  there are no user-facing behavior changes.**
- **The deterministic CBOR encoder is provably unaffected by the cbor
  bump.** v2.9.3's entire production diff is two `d.skip()` calls added to
  `parseToTime`'s error return paths in `decode.go`; `encode.go` is
  untouched, so `CoreDetEncOptions` and the encoder behind
  `internal/proof` are bit-identical to v2.9.2. Confirmed empirically:
  a JSON → CBOR → JSON → CBOR round-trip is byte-identical, and the
  v2.9.2 and v2.9.3 binaries emit the same bytes for the same bundle.
- **The hash algorithms are untouched by the `x/crypto` bump.** Not one
  line of `sha3/`, `blake2b/` or `blake2s/` changed between v0.54.0 and
  v0.56.0; the diff is `ssh/`, `acme/`, `ocsp/`, `x509roots` and a
  riscv64 poly1305 assembly file, none of which this binary imports. All
  six `truestamp hash` algorithm families still emit the published test
  vectors for `abc`.

### Security

- **Two upstream security fixes ride along, neither one an exposure this
  binary had.** `x/mod` v0.40.0 fixes CVE-2026-56865, an authentication
  bypass in `sumdb/tlog`'s `TileHashReader` where a slice of tiles was
  returned without being verified against its parents; this CLI imports
  only `x/mod/semver`, which is byte-for-byte unchanged in the range.
  `x/crypto` v0.56.0 carries hardening around CVE-2026-46595 in `ssh/`,
  which was already patched in v0.52.0 and which this binary never
  imported. `govulncheck` reports 0 called and 0 imported vulnerabilities;
  the single residual module-level finding (`GO-2026-5932`,
  `x/crypto/openpgp` unmaintained, no fix available) is pre-existing and
  unreachable.

## [0.13.0] - 2026-09-03

The next release is a breaking one: proof bundles in the pre-publication
draft layout are no longer readable, and every proof must be regenerated.

### Changed

- **The CLI now speaks version 1 of the proof bundle format as published
  on 2026-09-03.** The pre-publication draft layout (short keys `v`, `t`,
  `s`, `b`, `cx`, `ip`, carried `metadata_hash` and block-hash fields) is
  refused outright with the hard rejection `unsupported_layout` and the
  holder is told to regenerate the proof; no second code path for it
  exists here or in any other verifier. Version 1 uses long keys
  (`version`, `type`, `generated_at`, `public_key`, `signature`, `subject`,
  `inclusion_proof`, `block`, `block_path`, `commitments`,
  `signing_key_event`), carries `type` as a registry name, carries every
  metadata map instead of its digest so nothing in a bundle is opaque,
  names the on-chain value `epoch_merkle_root` on both chains, and adds
  three things a verifier can now check: the **witnesses** an item's
  metadata commits to (the head block and the three entropy observations
  captured at submission), an optional **block path** linking the head
  block to the containing block, and an optional **signing key event**
  binding the signing key to a chain-committed ledger block. See
  `kb/proof-bundle-format.md`.
- **The verifier is a port of the reference verifier.** Every step of
  whitepaper Appendix E runs in the reference's order with its wording:
  the metadata hashes are derived (0x12, 0x22, 0x33) rather than read,
  the Witnesses and Signing Key Event groups are new, each entropy
  witness is re-fetched from its source online, and the submission window
  reports its two edges the way E.20 specifies: Submitted Before passes on
  the earliest confirmed commitment, Submitted After passes on the latest
  source-confirmed witness, and both stay informational offline. An item
  with no file hash given an expected hash now warns instead of skipping.
  A `--type` mismatch is the hard rejection `subject_type_mismatch` rather
  than a failing row. Conformance is pinned in `internal/verify`: the
  three production bundles reproduce the reference verifier's reports row
  for row, the Appendix D bundle contains every D.4 row, the tamper table
  matches both the reference and the server, every Appendix C vector and
  D.3 value reproduces, and an online run contains every row of the
  server's own reports.
- **The terminal report is the reference verifier's shape**: a short
  bundle header, the five categories in Appendix E.22's display order,
  `[PASS]`/`[FAIL]`/`[WARN]`/`[SKIP]`/`[INFO]` badges with the group and
  message, the counts line, whether a file hash was provided, and the
  verdict with its two explanatory sentences. `--json` now uses the same
  field names as the Truestamp API's `/proof/verify` result (`passed`,
  `steps`, the five counts, `hash_provided`, `expected_hash_provided`,
  `hash_matched`, `proof_version`, `skipped_external`, `temporal`) plus
  `verifier` and, for a hard rejection, `rejection`, so a CLI report and
  an API report are directly diffable. The `result`, `subject`,
  `hash_comparison`, `issues`, `verification_notes` and `summary` keys of
  the old document are gone.
- **CBOR decoding is a value-space conversion.** A CBOR bundle (tag 55799
  or bare) is converted to the equivalent JSON document by Appendix E.3's
  field-type correspondence and then parsed exactly as JSON, so the two
  serializations grade one bundle identically. Every map that is a JCS
  preimage (claims, entropy, both metadata maps, every witness payload) is
  validated against the JSON value space; a byte string, tag, `undefined`,
  non-finite float, non-text key or invalid UTF-8 inside one is
  `invalid_subject_data`. `inclusion_proof` and `epoch_proof` are text in
  CBOR, as the schema says.
- `truestamp verify` gains `--expected-hash` (the older `--hash` remains
  as an alias), `--keyring <file>` to pin a local copy of
  `/.well-known/keyring.json` (an online run without one fetches the live
  keyring; an offline run reports the binding as not checked), and
  `--offline` as the plain-language spelling of `--skip-external`.
  `--remote` now forwards `skip_external` and renders a server-side
  rejection like a local one. The config key `verify.keyring`
  (`TRUESTAMP_VERIFY_KEYRING`) pins a keyring persistently.
- `truestamp download` gains `--witnesses all|none|<list>` selecting which
  witness details the bundle carries, and names the file
  `truestamp-<type>-<id>-compact.<ext>` or `-partial` for the two smaller
  variants. Downloaded JSON is re-indented without re-encoding, so a
  large integer in a claims map survives exactly.
- `truestamp convert proof` follows the new model: hash slots become byte
  strings, JCS-preimage maps keep the JSON value space, key order is
  preserved on the way out, and numbers are never rounded.

### Added

- `truestamp inspect <file>` prints a bundle's key fields (format,
  version, type, ids, the witnesses committed and carried, the block, the
  commitments, the signing key event) without verifying anything, as text
  or `--json`.
- Shared golden test data under `testdata/`: a real production item in all
  three variants and as CBOR with the reference verifier's and the
  server's reports, the tamper table, the Appendix D bundle with its
  derivation trace, the Appendix C vectors, and a staging item whose
  bundle carries a real Bitcoin regtest commitment with its raw
  transaction and txoutproof. The draft-layout fixtures, samples and
  entropy generator are gone.

### Removed

- The `Subject Type`, `Verification Notes` and `Server Verdict`-adjacent
  display groups, the card-style terminal renderer, and the CLI-specific
  `--json` document described above.
- The draft-layout shipped samples under `samples/`.

### Security

- **Go toolchain bumped to 1.26.8.** Go 1.26.5 carried five standard
  library vulnerabilities this binary reaches (GO-2026-6218 quadratic
  `net/url` path resolution, GO-2026-6090 unbounded post-handshake
  messages in `crypto/tls`, GO-2026-6089 the `net/http` h2c read-header
  timeout, GO-2026-5972 `encoding/asn1` recursion depth, GO-2026-5026
  `net/http` Punycode labels), all fixed in 1.26.6. `task vuln-check` is
  clean again on the new pin.

### Documentation

- `kb/proof-bundle-format.md` and `kb/verification-steps.md` describe the
  published format and the ported verifier; `README.md`, `EXAMPLES.md`,
  `CLAUDE.md` and the rest of `kb/` follow. The vocabulary is the
  whitepaper's: commitments (never anchors), the submission window and its
  submitted-after and submitted-before edges, witnesses, head and
  containing blocks, complete and compact bundles.

## [0.12.1] - 2026-07-30

A documentation audit checked every markdown file and Go comment in the
repository against the code that backs it. Most of what it turned up was
prose drift, corrected below without ceremony. Two findings were real
defects: a security property the code claimed but had never implemented,
and an upgrade command that could not work on Windows.

### Security

- **Redirects that downgrade `https` to `http` are now refused.** The
  keyring fetch documented itself as not following redirects that strip
  TLS. It followed them: no `CheckRedirect` was ever installed on the
  shared HTTP client, so Go's default applied and an `https` request
  would follow a redirect to a plaintext host without complaint. That
  matters most for the keyring, because substituting it substitutes the
  signing keys, and every downstream signature then validates against
  the substituted key. The client now refuses any `https` → `http`
  redirect and restores the 10-hop cap that supplying a redirect policy
  otherwise removes entirely. Cross-host redirects that stay on `https`
  are still followed: they remain authenticated by the CA chain, and
  `truestamp upgrade` needs them to fetch GitHub release assets.

### Fixed

- **`truestamp upgrade` printed an unusable `go install` command on
  Windows.** The instruction was assembled by hand from the repository
  slug, which carries no host, so it read
  `go install truestamp/truestamp-cli/cmd/truestamp@latest`, a path
  `go install` rejects. It now prints the full module path. Windows is
  print-only for `upgrade`, so this was the whole upgrade path for
  those users, and no test covered the string.
- **Two documented `truestamp create` invocations could not run.**
  `README.md` showed `truestamp create --file document.pdf` and
  `truestamp create -c claims.json`; both exit 1. Those flags take an
  optional value, so a space-separated path is parsed as a positional
  argument instead of as the flag's value. The documented spelling is
  now `--file=` / `-c=`. `EXAMPLES.md` separately described the older
  failure mode, in which the interactive picker opened and the typed
  path was silently discarded; a guard added since rejects the
  invocation up front and names the `=` form as the fix.

### Documentation

- **Reference material moved out of `CLAUDE.md` into a `kb/`
  directory.** The file had reached 92,000 characters, all of it read
  for every task. Content reconstructible from `--help`, the package
  manifest or `find` was dropped, and the reference material behind it
  now lives in `kb/` behind an index, read on demand. Prohibitions
  stayed in `CLAUDE.md`: a rule in a file nobody opens is not a rule.
  `docs/engineering/console.md` moved to `kb/console/` and split by
  package, it was contributor documentation that `docs/` published by
  accident of placement, and `get.truestamp.com/engineering/console.*`
  now returns 404.
- **111 statements that disagreed with the code were corrected** across
  the markdown files and Go comments. Among them: a comment declaring
  reconnect-with-backoff "intentionally NOT in V1" in the file that
  implements it, a claim that OAuth rides a `Bearer` header on the
  console WebSocket upgrade (it cannot, a Phoenix upgrade never sees
  that header, so the token travels as a query parameter), a package
  describing itself as the set of hash algorithms the backend accepts
  when it is in fact the CLI-facing set, and `--remote`'s flag help
  still requiring `--api-key` after OAuth became the default.

## [0.12.0] - 2026-07-28

Conformance pass against Appendix E of the Truestamp whitepaper, the
normative specification for an independent proof verifier. The headline
change is that a bundle's verdict is now a function of the bundle and
nothing else: not the filename it arrived under, not which wire encoding
carried it, and not whether a third-party service happened to answer.

### Added

- **`--json` now carries the complete step record.** A new top-level
  `steps` array reports every check with its `group`, `category`,
  `status` and `message`, in Appendix E.22's category order. The two
  filtered views beside it drop passing rows (`issues` keeps failures,
  warnings and skips; `verification_notes` keeps the Verification Notes
  group plus every info row), so three of the whitepaper's fourteen
  reference rows previously survived `--json` as nothing but a count.
  `hash_comparison` is now always emitted and gained distinct `supplied`
  and `matched` booleans, because "no expected hash was given" and "one
  was given and did not match" are different facts. Also new for script
  consumers: a top-level `signatures_checked` boolean, an `info` count
  inside `summary`, an `external_check` string
  (`confirmed` / `skipped` / `failed`) on each commitment, and a
  `skipped` value for `issues[].severity`.
- **`--json` reports a structural refusal as data.** A bundle refused
  before any check runs now emits
  `{"result":"rejected","rejection":{"code":...,"detail":...}}` with a
  stable identifier from the whitepaper's error taxonomy
  (`not_a_json_object`, `invalid_subject_type_code`, `missing_block`,
  ...) instead of an English sentence, so independent verifiers can be
  compared on the identifier. Exit code is still 1, and human output is
  unchanged.
- **Bare-map CBOR proof bundles are accepted.** Appendix E.3 requires a
  verifier to read CBOR both wrapped in the self-describing tag 55799
  and as a bare map. Only the tagged form was recognized before, so an
  untagged bundle fell through to the JSON parser and was refused.
  `verify`, `convert proof` and every other CBOR reader now take both,
  and the JSON, tag-55799 CBOR and bare-map CBOR encodings of one
  bundle produce byte-identical reports.
- **Portability reporting for large integers.** A document carrying an
  integer outside +/- 2^53 is not portably verifiable by a strict
  RFC 8785 implementation, which Appendix E.4 requires a verifier to
  say rather than hide. `truestamp jcs` and `truestamp hash --jcs`
  print an advisory stderr line naming the offending literals (exit
  code unchanged, suppressed under `--silent`, replaced by an
  `oversized_integers` field under `--json`), and `truestamp verify`
  surfaces it as a warning row on the Subject Data step.
- **`truestamp create` refuses claims it could never verify back.** An
  integer outside +/- (2^53 - 1) anywhere in the claims is rejected
  before the network call, naming every offending path, because a
  verifier that parses JSON numbers as IEEE-754 doubles would derive a
  different `claims_hash`. `--json` emits
  `{"error":"unsafe_integer","message":...,"violations":[...]}` with
  the value and the bounds as JSON strings, so a consumer that parses
  with doubles cannot round the very numbers being reported. Claims
  that cannot be canonicalized under RFC 8785 at all (a float literal
  overflowing a double, for instance) are refused for the same reason,
  and a claims document carrying trailing content after the object, or
  a bare `null`, is now an error instead of a silently accepted prefix.
- **Two informational rows naming which temporal edge a bundle can
  establish.** Appendix E.20 requires a verifier that has not retrieved
  the previous block and its entropy leaves to report the
  submitted-after edge as *not established from the bundle*, never as
  established. `Submitted Before` names the commitment transaction
  that, once confirmed on chain, establishes the earlier edge;
  `Submitted After` says plainly that the later edge cannot be
  established from a bundle alone. Both are `info` rows and cannot move
  a verdict. The Submission Window pass also now carries E.20's
  qualifier, "asserted by Truestamp, not externally verified".

### Changed

- **Report step groups follow the whitepaper's normative table.**
  the group that reported the id ordering is now `Submission Window`; the keyring cross-check
  moved out of `Signing Key` into its own `Key Binding` group (decoding
  a public key and binding it to Truestamp are separate claims, and
  only the second needs the network); a `Temporal Info` timing row
  carries the display timeline; and the "file hash not verified"
  advisory moved from `Verification Notes` onto `Hash Comparison`.
  Scripts that match on group names in `--json` output must be updated.
- **`truestamp verify` no longer infers `--type` from the input
  filename or URL basename.** A subject type is read only from the
  bundle's signed `t` field (Appendix E.24). The previous behaviour
  made the verdict a function of the filename in both directions: a
  name matching the `truestamp-<stem>-<id>.<ext>` download convention
  silently asserted a type, failing a cryptographically sound proof
  when the two disagreed, and renaming away from that convention
  silently dropped the assertion. A file named
  `truestamp-beacon-<id>.json` may legitimately carry `t = 10`: the
  beacon show page generates exactly that, and so does the sample
  bundle shipped in this repo, so the common case was a false failure.
  It also reached the wire: the inferred type was posted as `data.type` on
  `--remote`, where the server's rejection surfaced as an opaque API
  error with no report at all. Pass `--type` explicitly to keep the
  assertion; with it unset no Subject Type row is emitted, nothing is
  posted, and the `(inferred --type ...)` stderr hint is gone. The swap
  the inference claimed to catch is already caught cryptographically:
  `t` is inside the signed payload, so relabelling a bundle breaks its
  signature.
- **Hash fields must carry Appendix E.4's lowercase-hex encoding.** Go's
  hex decoder accepts either case, so a bundle whose `mh`, `ph`, `mr`
  or `kid` had been upper-cased verified as sound while its bytes
  differed from the canonical form the producer emits. Uppercase is now
  a graded step failure naming the field and the offset rather than a
  parse abort, so the rest of the report still renders.
- **`--hash` on a subject that commits to no file hash is a skip, not a
  failure.** Supplying `--hash` for an entropy or block proof reports a
  visible skip explaining that the flag does not apply, and contributes
  nothing to the verdict.
- **External confirmation is tri-state.** A commitment records whether
  its external lookup was confirmed, skipped, or ran and failed; the
  terminal render distinguishes `(external verification skipped)` from
  `(external verification failed)`. Previously any non-confirmation
  rendered identically, and `--json`'s `externally_verified` was
  unconditionally `true` on the remote path.
- **The proof-bundle hash-shape check reports as info, not pass**,
  matching the whitepaper's reference report.
- **The `Structure` step now asserts Appendix E.8's `v == 1` and nothing
  else.** The four other propositions it used to carry (registered `t`,
  block present, block id and Merkle root present, non-empty `cx`) all
  became hard rejections under E.6, where they abort before any step
  runs. **`Signing Key` makes no comparison** against the bundle's
  stored key ids either, because key rotation legitimately makes them
  differ; subject-kid tampering is still caught, because `kid` is an
  input to the composite hash.
- **`verify --remote` asserts `--type` client-side** and forwards it to
  the server only when the assertion already holds. Forwarding a
  mismatching type made the server answer 4xx and the caller got a bare
  error string with no report, the opposite of what the flag is for. A
  mismatch now produces the same `Subject Type` failure row local mode
  produces, alongside everything else the server checked.

### Removed

- **Dead cryptographic code that implemented the wrong thing.**
  `tscrypto.ComputeProofHash` built the *pre-restructure* signature
  payload and sat in the same file, under a near-identical doc comment,
  as the correct one, with zero production callers and six test
  references, so the wrong format was actively pinned by the suite. A
  future editor who called it would have got a silently wrong signature
  payload with green tests. Removed alongside `ComputeCommitmentHash`,
  `ComputeCommitmentDataHash`, `ComputeEntropyMetadataHash`,
  `LenPrefix`, `proof.CheckHexShape` and `proof.InspectBundleType`, all
  of which had the same profile. The `0x12` / `0x22` / `0x33` / `0x34`
  / `0x35` prefix constants stay: they are producer-side entries of a
  frozen registry mirrored whole on purpose, and a constant cannot be
  called with the wrong arguments.

### Fixed

- **Malformed CBOR-only bundles that verified as sound proofs are now
  refused.** All were present before this work. The type code `t` was read into a
  16-bit field, so `t = 65546` truncated to `10` and a bundle claiming
  an unregistered subject type verified, with exit 0, as a block. A
  non-integer `v` (`1.9`) or `t` (`20.5`) passed the version and type
  checks that their JSON equivalents fail. Wrapping `s.d` in the
  self-describing tag 55799 produced an unbounded family of
  byte-distinct bundles all valid under one signature. Duplicate map
  keys inside `s.d` gave one signed blob two readings, and the JSON
  path rejected the same document. Hex *text* was accepted where
  Appendix E.3 requires a byte string, and indefinite-length strings
  gave every field a second spelling. Invalid UTF-8 inside an `s.d`
  text string was silently replaced with U+FFFD and fed to the `0x11`
  preimage. The CBOR and JSON paths now accept the same value space.
- **`verify --remote` no longer fails open.** Four separate paths let a
  server-reported failure print `VERIFIED` at exit 0: a step object
  carrying no `status` key scored as a pass (Go's zero value), a status
  outside Appendix E.22's five silently became `info`, the server's own
  top-level `passed` verdict was parsed and never read, and a `result`
  carrying zero steps was treated as a clean run. Each is now a failure
  with a `Server Verdict` row saying which. Separately, `--remote`
  never performed E.7's `--hash` comparison at all:
  `hash_comparison.matched: false` and `result: "verified"` coexisted
  in one document. The client now performs the comparison itself, on
  the bundle it parsed, and treats the server's `hash_matched` as
  corroboration rather than as the answer.
- **`--skip-signatures` no longer prints "VERIFIED - proof is valid" for
  a bundle with a forged signature.** The verdict line now discloses
  that the signature was not checked, and a warn row states that the
  run establishes nothing about who issued the proof. The Signing Key
  step still runs under the flag, deliberately: skipping it would let
  an undecodable `pk` produce a report with no failure in it.
- **The report attributes the signature to the key that actually signed
  it.** It reported `b.kid`, the block's stored key id, which under the
  key rotation Appendix E.9 explicitly blesses is a different key from
  the one the signature verifies against. The signer is now the
  `pk`-derived key id everywhere it is described as such; `b.kid` is
  still reported verbatim where the block itself is being described.
- **`--hash` reports what was supplied separately from whether it
  matched.** `hash_comparison.supplied` was `false` on every run where
  the comparison did not take place, including runs where a hash *was*
  supplied, the exact conflation the field was added to prevent.
  Supplying `--hash` for an item that timestamped its claims content
  directly (and therefore carries no `s.d.hash`) also fabricated a
  `HASH MISMATCH` against an empty string; it is now a skip that says
  why.
- **An upstream service that answered about the wrong thing no longer
  decides a verdict.** A Blockstream response naming a *different*
  block was reported as `confirmed` with `externally_verified: true`,
  while a 2xx body omitting `height` failed a sound proof. A Horizon
  transaction response carrying no `memo_type` was graded as a chain
  disagreement. A 200 that is not a keyring document at all (`{}`,
  `null`, `{"version":"1"}`) failed the proof, where the reference
  verifier skips. Each is now an identity or shape check that grades
  the response unusable, a skip, leaving only a source that answered
  *about the right object* and disagreed able to fail a proof.
- **An unreachable external service no longer fails a sound proof.**
  Keyring, Horizon, Blockstream and NIST lookups are graded on a typed
  availability taxonomy: only a service that answers and *disagrees*
  fails a step. Transport errors, timeouts, 5xx, 429, and (for an
  entropy source) 404 are reported as skips. A Stellar commitment whose
  network is absent or unrecognized resolves to the testnet Horizon
  rather than failing unverified.
- **Fail messages no longer assert things the run did not establish.**
  The E.7 advisory claimed "the proof itself is verified" inside
  reports that went on to fail and in runs where no signature was
  checked. A signature step that aborted before verifying anything was
  explained as "may have been tampered with". A Bitcoin merkle failure
  was explained as an item-inclusion failure, in reports whose
  Inclusion Proof row passed. A skipped Bitcoin lookup said "no public
  API for " with an empty network name. An Inclusion Proof pass named
  an absent block (`Inclusion proof to block  (2 steps)`). E.20's
  ordering violation read `X is AFTER committed block time X` at second
  resolution because both timestamps were rendered without their
  milliseconds.
- **The Block Hash step checks preimage width, not just field
  presence.** A bundle with short `b` fields produced "Block hash
  derived (0x32)" over a 141-byte preimage where Appendix E.14 frames
  157.
- **Bundles the parser used to refuse now produce a report.** Only the
  hard rejections Appendix E.6 enumerates abort verification; a wrong
  or missing bundle version, a malformed key or signature, and
  wrong-sized hash fields are now graded as failing report steps
  instead of aborting with no report at all. Conversely a missing `ep`,
  a missing commitment root key, and several other structural defects
  that used to slip through are now refused outright.
- **Hash and digest comparisons are constant-time**, including E.21's
  NIST `outputValue`, which was also still case-sensitive. The Bitcoin
  OP_RETURN extractor now takes the push data of the first `0x6a`
  output, per Appendix E.19, rather than scanning past a malformed or
  oversized one to a later output that happens to look well-formed.
- **`truestamp jcs` and `truestamp hash --jcs` no longer canonicalize
  RFC-8259-invalid JSON into a different valid document.** Unescaped
  control characters inside strings, and documents nested past the
  decoder's frame limit, are now rejected rather than silently
  rewritten.
- **`truestamp jcs` and `truestamp hash --jcs` no longer round integers
  larger than 2^53.** Both are documented as the way to recompute a
  `claims_hash` locally, and both round-tripped every JSON number
  through an IEEE-754 double, so `9007199254740993` canonicalized as
  `9007199254740992` and produced the wrong digest. Canonicalization
  now runs through the new `internal/jcs` package, which preserves such
  literals verbatim (matching the Truestamp producer and the
  whitepaper's Appendix C.2a vectors) while delegating key ordering,
  string escaping and float formatting unchanged to the underlying
  RFC 8785 library. Output for any document inside the safe range is
  byte-identical to before, so no existing digest moves.
- **`truestamp convert proof --to json` no longer rewrites numbers or
  reorders keys.** Pretty output is the default and it re-parsed the
  bundle through a generic decoder, rounding integers above 2^53 and
  re-sorting object members alphabetically. It now re-indents the
  marshaled bytes without re-encoding them, so the output is a faithful
  rendering of the wire bundle and agrees with `--compact`.
- **`truestamp verify` no longer invents a portability warning for a
  CBOR bundle carrying a large float**, and such a bundle survives a
  CBOR to JSON to CBOR round trip instead of becoming non-re-encodable.

### Developer experience / tests

- **A conformance suite that pins the report, not just the exit code.**
  `TestAppendixD4_Conformance` runs the vendored Appendix D.1 bundle
  and checks Appendix E.25's one-way containment against the D.4 table;
  a golden report additionally pins every row's message text, which
  containment by construction cannot see; and a set of status-direction
  tests assert that a `fail` cannot be downgraded to a `skip`, that a
  `skip` cannot be promoted to a `pass`, and that no failure message
  reads as a positive assertion.

### Documentation

- Corrected several long-stale claims in `CLAUDE.md`: the entry point is
  `cmd/truestamp/main.go` (not a repo-root `main.go`); the global-flag
  table documented `--api-url` and `--keyring-url`, which the binary
  rejects in favour of the single `--base-url` origin every service URL
  derives from (consolidated back in 0.8.0); the logging env vars are
  `TRUESTAMP_LOGGING_LEVEL` / `TRUESTAMP_LOGGING_FILE`, named after the
  config section rather than the flag; Stellar's `net` is not strict;
  the fuzz-target inventory was 12 targets short; and
  `internal/hashing`'s 14-algorithm registry and `internal/tscrypto`'s
  12-entry wire registry are deliberately different and must not be
  reconciled. The same flag corrections were applied to `README.md` and
  `EXAMPLES.md`.
- A second documentation pass checked every documented flag, environment
  variable, command and file path against the built binary and the
  filesystem, and corrected what disagreed: the Verification Steps list
  described a `Signing Key` step that compares key ids and skips under
  `--skip-signatures` (it does neither) and a `Structure` step carrying
  four checks it no longer makes; the `download --type` vocabulary was
  documented as `auto|item|entropy|block|beacon`, three of which the
  binary rejects, and the same file contradicted itself two hundred
  lines later; the signature payload's `kid` slot was documented as
  `b.kid` hex-decoded, which is what Appendix E.9 explicitly forbids and
  would reject every rotated-key proof; the default log file was named
  `console.log` rather than `truestamp.log`; and `README.md` showed a
  `truestamp download <uuidv7>` invocation that exits with an error.
- **The egress table now lists the NIST Randomness Beacon.** `CLAUDE.md`'s
  "External API Calls" table and `EXAMPLES.md`'s offline section both
  listed three outbound destinations. There are four: an `entropy_nist`
  bundle is verified against `beacon.nist.gov` by default. That table is
  the one place a security reviewer looks to answer "what does this
  binary talk to?".
- **Every cross-repository reference was re-pointed.** The
  `truestamp-v2/docs/` tree these documents cited no longer exists; its
  contents moved to that repo's `kb/` knowledge base and `whitepaper/`
  directory. `CLAUDE.md` now names `whitepaper/whitepaper.typ`
  (Appendix E) as the normative specification and
  `whitepaper/verify_proof.exs` as the reference verifier, with the
  byte-prefix registry, wire format, beacon API and console WebSocket
  protocol pointing at their `kb/` locations. Every path was verified to
  exist.

## [0.11.1] - 2026-07-23

### Changed
- **Dependency and toolchain refresh.** Brought the bundled Go modules up to
  their latest compatible versions, notably `golang.org/x/crypto` and the
  Charm TUI libraries (bubbletea / bubbles / lipgloss), and migrated the
  Bitcoin commitment parsing onto btcsuite/btcd's v0.26.0 `/v2` submodules.
  The btcd change is a behavior-preserving module restructure (same package
  APIs), verified byte-identical against the real-transaction, txoutproof, and
  BIP 37 partial-merkle-tree test vectors. No user-facing behavior changes.
- **Build and CI hardening.** Refreshed the pinned developer toolchain
  (goreleaser, cosign, syft, gosec, govulncheck) and the GitHub Actions, and
  made CI run the mise-pinned lint / vulnerability tools through the Taskfile
  tasks instead of `go install ...@latest`, so CI and local checks share a
  single source of truth for tool versions and can no longer drift.

## [0.11.0] - 2026-07-23

### Changed
- **Entropy observation timestamp is now `inserted_at`, following a server
  rename.** The Truestamp service renamed the entropy observation's record
  timestamp from `captured_at` to `inserted_at` (the Ash default). It is the
  same value, the moment Truestamp recorded the observation, and no hash or
  signature covers it, so proof verification is completely unaffected.
  `truestamp verify --remote` now reads the server's `inserted_at` temporal
  key, and the `--json` verification output emits the timeline timestamp under
  `inserted_at` instead of `captured_at`. No dual-key back-compat is kept.
  Scripts that parse `.timeline.captured_at` from `--json` output must switch
  to `.timeline.inserted_at`. The entropy subject's own `captured_at` (the
  upstream NIST pulse / Bitcoin block / Stellar close time) is a distinct
  value the server did not rename and keeps its name.

### Security
- **Go toolchain bumped to 1.26.5.** Picks up the standard-library
  `crypto/tls` fix for GO-2026-5856 (an Encrypted Client Hello privacy leak).
  Release binaries and `go install` builds are now produced with the patched
  toolchain.

## [0.10.0] - 2026-06-24

### Added
- **Create teams from the CLI and the console.** A new `truestamp team
  create [name]` subcommand and a keyboard-driven create-team modal in the
  console Teams pane (open with `c`) both create a team via
  `POST /api/json/teams`, the authenticated user becomes the owner and the
  owner membership is created server-side. The subcommand takes
  `--ownership-model creator_retains|team_retains`, `--set` (make the new
  team active), and `--json` (including a parseable error object on
  failure); with no name on an interactive terminal it prompts for the name
  and ownership model. Creation is plan-gated server-side: the CLI attempts
  the create and renders the server's self-describing error, discriminating
  the plan-limit rejection (`teams.ErrTeamLimitReached`) from the
  ownership-entitlement rejection (`teams.ErrOwnershipNotEntitled`, marked by
  an `ownership_model` JSON:API `source.pointer`) and surfacing the server's
  actionable detail under a tailored banner. (Previously team creation was
  web-only.)

### Fixed
- **Console: keys typed into the create-team name field no longer switch
  panes.** While the create modal is open it is fully modal, the numeric
  pane-jump keys (`1`-`4`), `[` / `]`, and `?` land in the name field (so a
  team named "Q3" is typable); `ctrl+tab` / `ctrl+shift+tab` still switch
  panes, and `ctrl+c` still quits.

## [0.9.0] - 2026-06-24

### Added
- **OAuth 2.1 browser sign-in, now the primary authentication method.**
  `truestamp auth login` opens the browser and runs a loopback
  Authorization Code + PKCE (S256) flow, storing a short-lived access
  token plus a rotating refresh token in the OS keychain (with a 0600
  file fallback). A new `internal/auth` package unifies OAuth and the
  long-lived API key behind a single process-wide `Authorizer`:
  discovery-driven endpoints (RFC 8414) validated with issuer and
  same-origin pinning, a self-managed token cache that refreshes
  proactively and on demand, automatic single-use refresh-token
  rotation, and a reactive 401 → refresh → retry-once transport on the
  shared HTTP client. The six existing API call sites (`auth`, `team`,
  `beacon`, `create`, `download`, `verify --remote`) and the `console`
  WebSocket all authenticate through it. `auth login --api-key` keeps
  the interactive paste-a-key path; `auth logout` revokes the refresh
  token (RFC 7009) and clears the session; `auth status` and
  `config show` report the active credential, scopes, and token expiry.
- **Console WebSocket OAuth with an in-band keep-alive.** The console
  authenticates on the upgrade with an `access_token` query param and
  keeps a long session alive across token rotation without
  reconnecting: it proactively refreshes and pushes `token.refresh`
  over the live socket before expiry, with the server's `token_expired`
  push as a reactive refresh-and-redial safety net and a
  stop-and-prompt-re-login path for a dead session.

### Changed
- **Authentication is OAuth-first, API-key-second.** A long-lived API
  key remains the CI/headless path via `--api-key` or
  `TRUESTAMP_API_KEY`; an explicitly-provided key takes precedence over
  a stored OAuth session so automated environments stay deterministic.
  Help text, `config show`, and the "not authenticated" guidance across
  `team` / `beacon` / `create` / `download` / `verify` / `console` were
  reworded for the new model. Secret redaction was extended to OAuth
  access/refresh tokens, authorization codes, and PKCE verifiers in both
  query-string and JSON forms. New fuzz targets `FuzzDiscoveryValidate`
  and `FuzzSessionDecode` harden the discovery-document and token-store
  parsers.

### Security
- New dependencies `golang.org/x/oauth2`, `github.com/zalando/go-keyring`,
  and `github.com/cli/browser`. Refresh tokens live in the OS keychain
  (0600 file fallback), never in `config.toml`; access tokens are
  short-lived; the loopback callback enforces the PKCE `state` before
  accepting an authorization code; and the discovery document's endpoints
  are pinned to the configured origin.

## [0.8.2] - 2026-06-11

### Security
- **Go toolchain 1.26.3 → 1.26.4.** Picks up three stdlib CVE fixes
  that all sit on this CLI's HTTPS client path: CVE-2026-42504
  (net/textproto, attacker-controlled server could inject unescaped
  content into errors surfaced by net/http clients reading MIME
  headers), CVE-2026-42507 (mime, CPU exhaustion decoding malicious
  MIME headers), and CVE-2026-27145 (crypto/x509, quadratic
  `VerifyHostname` cost on large DNS SAN lists during TLS
  verification). `task vuln-check` is clean on 1.26.4.

### Changed
- **Toolchain pins bumped in `.tool-versions`** after vetting each
  upstream changelog: goreleaser 2.15.2 → 2.16.0 (XZ archive support,
  secret-redaction hardening in 2.15.3; the newly-deprecated `brews:`
  config section does not affect us, `.goreleaser.yaml` already uses
  `homebrew_casks`, and `goreleaser check` validates clean), cosign
  3.0.6 → 3.1.1 (Sigstore bundle format now the default; legacy
  detached-signature `verify-blob` used by `truestamp upgrade` and
  `install.sh` keeps working in v3, flag removals land in cosign v4),
  syft 1.42.4 → 1.45.1, caddy 2.11.2 → 2.11.4 (upstream security
  patches; dev-docs server only). shellcheck and websocat were already
  current.
- **Go module dependencies updated across the board**: bubbletea
  v2.0.7 (mouse-handling race fixes that directly benefit
  `truestamp console`), koanf v2.3.5, x/crypto v0.53.0, x/mod v0.37.0,
  x/term v0.44.0, and notable indirects btcec v2.5.0 + btcutil v1.2.0
  (first releases on btcsuite's post-module-split graph, the new
  `chainhash/v2` module enters the graph via btcec; the breaking
  `*/v2.0.0` btcsuite line was deliberately *not* taken), fsnotify
  v1.10.1, x/sys v0.46.0. No breaking changes per upstream release
  notes. Verified with the full test suite between each update group,
  `task precommit-full`, and `task fuzz-deep` across all 64 fuzz
  targets with no new reproducers.
- **Go lint/vuln tooling pinned via mise** (`staticcheck`, `gosec`,
  `govulncheck` in `.tool-versions`) instead of `go install ...@latest`,
  keeping `task lint` and `task vuln-check` reproducible across
  machines and Go toolchain bumps (#19).

## [0.8.1] - 2026-05-27

### Fixed
- **Self-upgrade backup vanished for binaries older than 7 days.**
  `selfupgrade.Replace` creates the timestamped `.bak.<rfc3339>`
  rollback file via `os.Rename(destPath, backupPath)`. On Unix,
  `rename(2)` leaves the file's mtime untouched, so the backup
  arrived carrying the previous binary's install-time mtime. When
  the previous install was more than 7 days old, the common case
  for users upgrading between releases, the `pruneOldBackups` call
  that ends `Replace` reaped the freshly-created backup before
  `Replace` returned. The CLI continued to announce the backup path
  on stderr while the file was already gone, silently breaking the
  manual-rollback safety net. Fix: `os.Chtimes(backupPath, now, now)`
  immediately after the backup is in place, so its mtime reflects
  the actual backup-creation time. Regression test
  `TestReplace_BackupSurvivesAgedPriorBinary` backdates the source
  file 30 days before calling `Replace` and asserts the backup
  survives with the old contents and a refreshed mtime, the
  failure shape the previous test
  (`TestReplace_WithExistingBinary_CreatesBackup`) couldn't catch
  because its `os.WriteFile`'d destination always had a near-now
  mtime well inside the 7-day window. Discovered while verifying
  the v0.8.0 release upgrade against a 33-day-old `install.sh`
  binary.

## [0.8.0] - 2026-05-27

### Added
- **`truestamp console` interactive TUI.** New subcommand opens a
  long-lived, authenticated WebSocket to the Truestamp backend
  (multiplexed Phoenix Channels: `console:lobby` for commands +
  stream events, `console:clock` for server-time ticks) and renders
  four panes, **Monitor** (toggleable stream subscriptions with a
  scrollable, reversible event waterfall; 24h time-windowed
  retention, 100k hard cap), **New Item** (form + live
  `items.created → items.committed` lifecycle card with a leading
  "Submission mode" Select for external-hash vs.
  claims-as-source-of-truth), **Teams** (membership list + in-place
  team switch via `scope.switch_team`), and **Connection**
  (diagnostics with reconnect countdown, server-time clock, push
  counters, log file path, and a live third-party health-check
  table). Reconnect-with-backoff (1→2→5→10→30s), server-side
  first-event-immediate event coalescing into `<resource>.burst`
  summaries, two-stage readiness gate (socketReady / sessionReady).
  Architecture and wire-protocol notes in
  [docs/engineering/console.md](docs/engineering/console.md).
- **`truestamp beacon` subcommand.** Read-only access to the
  Truestamp beacons JSON:API at `/api/json/beacons/*`: `beacon`
  (default = `latest`), `beacon list`, `beacon get <uuidv7>`,
  `beacon by-hash <64-hex>`. Output is plain Unix-friendly text by
  default with optional `--json` / `--hash-only` / `-s` modes. The
  single-beacon card emits two shareable public-web links
  (`Details → {host}/beacons/<hash>` and
  `Verify → {host}/verify/beacon/<id>`) and renders unconditionally
 , localhost and plain-http hosts too, so links work when
  developing against a local server.
- **`truestamp team` subcommand.** `team list / show / set /
  unset`. `team list` emits a four-column `★/ID/NAME/ROLE` table
  over `GET /api/json/memberships?include=team`; `team set <id>`
  validates by reading `/teams/{id}` first so a typo or revoked
  membership refuses to write; `team set` with no arg opens an
  interactive picker; `team unset` reverts to the server's
  personal-team auto-fallback. Active selection persists in the
  top-level `team` key in `~/.config/truestamp/config.toml`. The
  console Teams pane (key `3`) is wired to the same source of
  truth, and `config show` / `auth status` both surface `Team Name`
  / `Team Role` rows alongside the bare id.
- **Claims-as-source-of-truth submission mode for `truestamp
  create`.** A second submission mode where no external file is
  required, the claims content itself is what gets timestamped,
  gated by a server-side meaningful-content rule (≥ 32-char
  description or non-empty metadata). The `--hash` / `--hash-type`
  pair is now co-required: both supplied (external-hash mode) or
  both omitted (claims-content mode). Mirrored in the console New
  Item pane via a leading `Submission mode` Select; hash + hash_type
  fields auto-hide in claims-content mode and the description field
  enforces the ≥ 32-char rule inline.
- **CLI-wide JSON logger with redaction and panic recovery.**
  `internal/logging` extends a single structured `slog` JSON logger
  across every subcommand. `internal/redact` scrubs api_key
  patterns from log payloads (security-critical, covered by the
  `TestRedactSecrets` fuzz target). A top-level panic recovery
  installs a `slog.Error("panic", ...)` handler that captures
  goroutine stacks before the process exits, so the console's
  Bubble Tea event loop never leaks an uncaught panic to a black
  terminal.
- **Third-party health checks in the Connection pane.** Probes
  Truestamp service (`{base_url}/health`), Truestamp keyring,
  NIST Beacon, Stellar Horizon (mainnet), and Blockstream every
  minute while the pane is open. Results sort problems first
  (failed → degraded → checking → unknown → ok). Manual refresh
  rate-limited to one run per 3 seconds.
- **`/release` Claude Code skill.** Canonical end-to-end release
  flow for this repo, documented at
  [.claude/skills/release/SKILL.md](.claude/skills/release/SKILL.md).
  Walks the full playbook (pre-flight quality gate, GoReleaser
  dry-run, CHANGELOG update, release PR + CI, signed annotated tag,
  release.yml watch, post-release artifact verification) and
  delegates partial-failure recovery to a sibling reference doc.
  `CONTRIBUTING.md` points at the skill as the normal way to ship.

### Changed
- **URL config consolidated into a single `base_url`.** Previous
  configs surfaced multiple endpoint URLs (api_url, keyring_url,
  websocket_url, health_url) that all derived from the same
  Truestamp deployment. The new `base_url` (default
  `https://www.truestamp.com`) is the single dial, `api_url`,
  `keyring_url`, the console WebSocket URL, and the health-check
  URL are all derived from it at config load, with the per-URL
  flags / env vars preserved for explicit override. `config show`
  renders the derived values alongside `base_url` so the source of
  truth is obvious.
- **Console monitor waterfall redesigned.** Table-driven layout
  via `lipgloss/v2/table`, mouse-wheel scrolling, deterministic
  reverse-chronological event ordering, ID column no longer
  truncates the primary id, scroll indicator pinned to the title
  row, footer state-aware to whichever pane is focused. Default
  focus on app launch goes straight to the events waterfall so
  `j/k`/arrows scroll without a leading Tab. Header status trimmed
 , plan + stream count moved to the Connection pane to declutter
  the Monitor.
- **New Item form ergonomics.** Migrated to `huh/v2`, the
  hash-type Select uses the canonical Display names shared with
  the watching screen, validation runs inline at the offending
  field with the three checks (algorithm registered, even-length
  hex, length matches algorithm) mandatory in every code path,
  `?` toggles help by growing the body (no longer resizing the
  screen), watching screen drops the card border + fixes line
  wrap, esc returns cleanly to the form, and quit prompts for
  confirmation so an accidental ctrl-C doesn't lose a submission
  in flight.
- **Go toolchain pinned to 1.26.3.** `.tool-versions` (single
  source of truth for CI via `mise`) and `go.mod` both bumped from
  1.26.2, see Security below.

### Fixed
- **Health-check latency flake on fast loopback.** The Connection
  pane's `checkHealthTarget` rounded `time.Since(start)` to
  milliseconds at storage time. On a fast macOS runner the
  in-process httptest.Server round-trip completes in under 500µs,
  so the value collapsed to `0s` and broke
  `TestCheckHealthTarget_OK`'s positive-latency assertion. The
  renderer in `connection.go` already rounds at display time, and
  `TestRenderHealthSection_IconsAndDetails` documents the storage
  contract by setting `r.Latency = 42_000_000` (42ms in
  nanoseconds). Storage-time rounding was wrong on both counts:
  it lost sub-ms signal and made "too-fast-to-measure"
  indistinguishable from "never measured". Removed.

### Security
- **Go 1.26.2 → 1.26.3** clears two stdlib advisories surfaced by
  `task vuln-check`: **GO-2026-4971** (panic in `net.Dial` /
  `LookupPort` on Windows NUL bytes; reachable via
  `httpclient.DownloadBytesCtx`) and **GO-2026-4918** (infinite
  loop in `net/http/internal/http2` on a bad
  `SETTINGS_MAX_FRAME_SIZE`). Both fixed in 1.26.3. The
  `.tool-versions` comment block records the bump rationale so
  future Go bumps can compare against a known baseline.

### Developer experience / tests
- **wschannel chaos test suite.** New `internal/wschannel` chaos
  tests under a `chaos` build tag exercise reconnect-with-backoff,
  topic rejoin replay, pending-call drain on disconnect, and
  api_key redaction under failure. `task test-chaos` runs them
  locally; the CI workflow runs them on every PR alongside the
  main test matrix.
- **wschannel codec fuzz tests.** Three new `FuzzXxx` targets
  cover Phoenix V2 array-form `Frame` unmarshal, reply parsing,
  and the api_key redactor. Seeds committed; CI replays them on
  every run plus runs each for 30s of active mutation per push as
  part of the existing fuzz step.
- **Phased TUI refactor (six phases).** Migration to lipgloss/v2 +
  bubbletea/v2 + huh/v2 broken into reviewable slices: chrome
  package + keymap-driven footer (Phase 1), mouse wheel scroll on
  Monitor (Phase 2), canonical event projector + lipgloss/v2/table
  for the waterfall (Phase 3), New Item form migration to huh/v2
  (Phase 4), Connection pane polish via lipgloss/v2/table (Phase
  5), tests for chrome / events projector / keymaps (Phase 6).

### Dependencies
- `golang.org/x/crypto` 0.50.0 → 0.52.0
- `golang.org/x/mod` 0.35.0 → 0.36.0
- `github.com/btcsuite/btcd/chaincfg/chainhash` 1.1.0 → 1.2.0
- `github.com/fxamacker/cbor/v2` 2.9.1 → 2.9.2
- `github.com/knadh/koanf/parsers/toml/v2` 2.2.0 → 2.2.1
- `github/codeql-action` (workflow) 4.35.2 → 4.35.3
- `goreleaser/goreleaser-action` (workflow) patch bump

## [0.7.1] - 2026-04-23

### Changed
- **Release workflow gated on full CI.** `release.yml` now runs the
  `ci.yml` job as a prerequisite (via `workflow_call`) on the tagged
  SHA before GoReleaser starts. If the tag SHA fails lint, tests,
  staticcheck, gosec, or govulncheck, no artifacts publish, no tap
  PR opens, no half-released state to clean up. Adds a two-layer
  quality gate: ruleset-enforced CI on `main` pre-tag, plus a
  re-run on the tag SHA itself at release time.
- **Release pre-flight steps in GoReleaser job.** Before the real
  `goreleaser release`, the workflow now runs `goreleaser check`
  (validates `.goreleaser.yaml` syntax, catches a malformed config
  in under a second) and `goreleaser release --snapshot --clean`
  (full cross-compile dry-run: SBOM generation, archive creation,
  cask template rendering, surfaces platform-specific build
  breakage before anything touches GitHub Release or cosign).
  Tag-push → published release now takes ~7-9 min instead of ~4,
  in exchange for a half-publish-proof pipeline.
- **CI adds `staticcheck` and `gosec` steps.** Previously only run
  locally via `task lint`; now enforced on every PR and every
  `main` push. gosec exclusion list is kept in sync with
  `Taskfile.yml`'s `task lint` (same 11 exclusions, same
  justifications). Adds ~15s to CI runtime.
- **`ci.yml` is a reusable workflow.** Added `workflow_call:` to
  its triggers so `release.yml` can invoke it as a gate job.
  External-facing behavior on `push: main` and `pull_request`
  events is unchanged.

### Fixed
- **Stale flag references in docs.** `README.md:168` used
  `--output silent`; the actual flag is `--silent` / `-s`. Fixed.
  `Taskfile.yml`'s `task run` description hinted `[--verbose]` as
  an example `verify` flag; no such flag exists. Replaced with
  `[--skip-external] [--skip-signatures] [--json]`.
- **`task release-snapshot` fails offline.** The task ran
  `goreleaser release --snapshot --clean` without the `--skip=sign,publish`
  flags that the `.goreleaser.yaml` header comment documents as the
  correct local dry-run invocation. Without the skips, cosign tries
  keyless signing, which requires a GitHub OIDC token only the
  release workflow has, the local task sat waiting for a device-flow
  OAuth code it couldn't receive, then failed after five minutes.
  Fixed: task now matches the documented dry-run.
- **`CONTRIBUTING.md` release procedure updated for the
  `protect-main` ruleset.** The documented `jj git push --bookmark main`
  flow was written before the ruleset existed and is now blocked by
  the required-status-checks rule. Procedure rewritten to route the
  release commit through a PR (`release-vX.Y.Z` branch → rebase-merge)
  so CI runs on the exact SHA before it lands on `main` and then
  gets tagged. Added prose explaining the two-layer
  tests-green-on-this-SHA guarantee (ruleset at merge time +
  `release.yml` CI gate at tag time), a `git tag -v` verification
  step, and the expected shape of `release.yml`'s two-job flow.
- **Bug-report issue template.** `.github/ISSUE_TEMPLATE/bug_report.yml`
  was carrying a stale recommendation to pass `--output debug`
  (doesn't exist anywhere in the CLI). Template overhauled: added
  a subcommand dropdown, an install-method dropdown covering all
  six real install paths, an OS/arch dropdown, a subject-ID text
  input (ULID / UUIDv7) so maintainers can correlate bugs with
  server logs, a steps-to-reproduce field, and guidance on which
  values to redact before submitting. The stale `--output debug`
  hint is replaced with `--json` (which does exist).

### Security
- **Branch-protection ruleset (`protect-main`) active on `main`.**
  Not a code change, this is a repo-settings change, but
  documenting it here because it's load-bearing for the release
  flow: pushes to `main` (direct or PR-merged) now require the
  `Test (ubuntu-latest)` and `Test (macos-latest)` checks to be
  green on the exact SHA. Linear history is enforced; deletion and
  non-fast-forward pushes are blocked; no bypass actors. Pairs
  with the `release.yml` CI gate so a release tag can only point
  at a commit whose CI went green twice (once at merge time, once
  at tag time).

### Developer experience
- **Copyright / SPDX headers on every source file.** Previously
  only `.go` files carried the canonical two-line header; 11
  non-Go source files (GitHub workflow YAMLs, issue templates,
  `dependabot.yml`, `.goreleaser.yaml`, `Taskfile.yml`, the
  install shell scripts, and `defaults/config.toml`) did not.
  Now uniform across the tree, SBOM / license scanners see a
  consistent per-file license declaration. The TOML header
  propagates into user configs generated by `truestamp config init`.
- **Copyright year range rolled to 2019-2026.** `2021-2026` was
  the stale start-of-coverage in the canonical header; 2019 is
  the correct founding year. Applied uniformly across all 151
  header-carrying files.

## [0.7.0] - 2026-04-23

### Added
- **`cosign_path` config setting.** Operators can pin the absolute
  path to the `cosign` binary used by `truestamp upgrade` for
  release-artifact signature verification, defending against
  `$PATH` hijacking in hardened environments. Settable in
  `config.toml` as `cosign_path = "/abs/path"`, via the
  `TRUESTAMP_COSIGN_PATH` env var, or left empty for the default
  `$PATH` lookup. Validated at config load (must be absolute; empty
  is valid); existence and the executable bit are re-checked at
  use time inside `selfupgrade.resolveCosignBinary`. Surfaces in
  `truestamp config show` and is included in the first-generation
  config template written by `truestamp config init`.
- **HTTP `User-Agent` header** on every outbound request, stamped
  centrally from `httpclient.SetUserAgent` as
  `truestamp-cli/<version> (<os>/<arch>)`. Caller-set User-Agent
  headers are preserved (the GitHub client's existing
  `truestamp-cli-upgrade` UA is unchanged).
- **`inputsrc.ErrNoTTY`.** The interactive file picker (`--file`
  with no path) and URL prompt (`--url` with no URL) now fail fast
  with a clear error when stdin is not a terminal, instead of
  crashing inside the huh renderer.
- **Parallel multi-file hashing.** `truestamp hash a b c …` uses a
  bounded `runtime.NumCPU()` worker pool when three or more inputs
  are supplied. Arg order is preserved in the output; stdin
  sources force serial execution (pipes aren't concurrent-safe).
- **`truestamp download --help` exit codes.** The help text now
  explicitly documents exit-0 on success and exit-1 on any error.

### Changed
- **Self-upgrade tar extraction rejects non-regular entries.**
  `internal/selfupgrade.ExtractBinary` now refuses tar entries
  whose `Typeflag` is not `tar.TypeReg` (symlinks, hardlinks,
  devices, etc.). GoReleaser tarballs only ship regular files; the
  explicit rejection is defence in depth if archive provenance
  ever broadens.
- **`hasParentTraversal` simplified.** Removed an unused
  `filepath.SplitList` loop (which splits on PATH separators, not
  path segments, and whose body was empty anyway). The working
  `filepath.Clean` round-trip plus `slices.Contains(segments, "..")`
  check is retained and unchanged in behaviour.
- **`http_timeout` validation.** Zero and negative durations are
  now rejected at `config.Load` with a clear error. `http.Client`
  treats those as "no timeout" which would silently disable the
  guard.
- **`config show` layout.** New "Cosign Path" row under the
  General section, rendering `(auto: $PATH lookup)` when unset
  and the pinned absolute path otherwise.
- **`truestamp hash` worker pool.** The per-input hash path is
  unchanged for a single file or a stdin source; it's the
  multi-file case that now parallelises across cores.
- Release workflow: direct `gh pr merge --merge` on the
  homebrew-tap PR instead of `gh pr merge --auto --merge`. The
  tap's `protect-main` ruleset only blocks branch deletion and
  non-fast-forward pushes, no required checks or reviews, so
  nothing gates mergeability, and `--auto` rejected the
  instantly-clean PR with "Pull request is in clean status". The
  simplification removes a manual merge step that the 0.6.0
  release tripped over.

### Fixed
- **Keyring error chain.** `external.VerifyKeyring` now returns a
  `keyringNetError` wrapper that keeps the user-facing classified
  message as `.Error()` while `.Unwrap()` exposes the underlying
  `net.DNSError`, `net.OpError`, `tls.CertificateVerificationError`,
  `context.DeadlineExceeded`, etc. for `errors.Is`/`errors.As`
  callers. Previously the classification `string` replaced the
  chain entirely.
- **Cosign `$PATH` lookup hardened.** `selfupgrade.VerifyCosign`
  no longer falls back to `$PATH` when a pinned path is
  configured, an operator who set `cosign_path` gets their
  chosen binary or a clear error, never a silent $PATH
  substitution. SHA-256 verification remains mandatory regardless
  of cosign status; cosign stays best-effort unless
  `TRUESTAMP_REQUIRE_COSIGN=1`.

### Security
- **Trust model documented for `external.VerifyKeyring`.** The
  function's doc comment now states explicitly that the keyring's
  authenticity is rooted entirely in TLS chain verification to
  the configured `keyring-url`, there is no in-band signature
  over the keyring payload, and spells out the implications for
  operators choosing a `keyring_url` value.
- **Defensive abs-path check on pinned cosign.** The path stored
  in `cosign_path` / `TRUESTAMP_COSIGN_PATH` must be absolute;
  relative paths are rejected at config load. This blocks a
  subtle CWD-bait class where `cosign_path = "cosign"` would
  otherwise resolve against whatever directory the CLI happened
  to run from. The `gosec` G703 warning on the consequent
  `os.Stat(pinned)` is suppressed with a targeted `#nosec` and
  justification, the input has been reduced to an
  operator-chosen absolute path on a CLI running with the user's
  own privileges, and the stat result only gates whether we
  return that exact path as a command to exec.

### Developer experience / tests
- **`t.Parallel()` added to 143 pure-logic unit tests** across
  `internal/{encoding,hashing,tscrypto,bitcoin,proof,selfupgrade}`.
  The two tests that use `t.Setenv` on shared keys
  (`TestVerifyCosign_missingBinary_*`) stay serial. Full suite is
  race-clean under `go test -race ./...`.
- **New regression tests:**
  `TestResolveCosignBinary_pinnedPath` (valid exec, missing,
  directory, non-executable, relative, five cases),
  `TestExtractBinary_rejectsSymlink`, `TestDefaultPickFile_NoTTY`,
  `TestDefaultPromptURL_NoTTY`, `TestLoad_NonPositiveHTTPTimeout`
  (both 0s and -1s), `TestLoad_CosignPathAbsolute` (four
  sub-cases), `TestLoad_CosignPathFromEnv`,
  `TestSetUserAgent_StampedOnOutboundRequests`.
- **Shared convert-subcommand flag helper.** `cmd/convert.go`
  exposes `addConvertCommonFlags(cmd)` so the five convert
  children (`time`, `id`, `keyid`, `merkle`, `proof`) register
  the shared `--json` and `--silent` flags through one call site,
  keeping defaults and help text in sync. `convert proof` still
  registers `--json` locally because its semantics ("JSON
  envelope", not "raw JSON output") warrant a different help
  string.
- **Documentation hygiene.** `CLAUDE.md`'s fuzz-target count
  updated 45 → 64 with a per-package breakdown (cmd:8,
  tscrypto:11, proof:7, bitcoin:6, selfupgrade:5, encoding:5,
  hashing:4, beacons:4, items:3, config:3, verify:2,
  upgradecheck:2, inputsrc:2, external:2). `Taskfile.yml`'s
  `fuzz-deep` description now spells out that reproducers the Go
  fuzz engine writes under `testdata/fuzz/FuzzXxx/` MUST be
  committed so `task test` replays them as permanent regression
  corpus. `README.md` and `CLAUDE.md` document the new
  `cosign_path` setting in their respective Global Flags tables,
  and the README's Upgrading section calls out the pin option
  alongside `TRUESTAMP_REQUIRE_COSIGN`.

## [0.6.0] - 2026-04-23

### Added
- **Proof format restructure.** The subject-kind discriminator moves
  from the string `s.src` to a top-level integer `t` that identifies
  both the subject and every external-commitment chain. The byte is
  emitted as a 2-byte big-endian u16 right after the version byte in
  the Ed25519 signing pre-image, so flipping `t` on a bundle without
  re-signing breaks signature verification, real cryptographic
  domain separation between subject kinds. Frozen type-code registry
  (single source of truth at `internal/proof/ptype/ptype.go`):
  - `10` block · `20` item · `30` entropy_nist · `31` entropy_stellar
    · `32` entropy_bitcoin · `40` commitment_stellar · `41` commitment_bitcoin.
  The wire field `v` remains `1`; this is a structure-only refresh,
  not a new bundle version. Parser tightened: unknown `t` rejected,
  `cx` required non-empty, block proofs must not carry `s` / `ip`,
  non-block proofs must, every hash field decodes to the exact byte
  count declared by the CDDL schema (32 for hashes, 4 for kid, 32
  for pk, 64 for sig). Opaque failures three steps into the pipeline
  now surface as "pk must be 32 bytes, got 31" at parse time.
- **Beacons are first-class proof subjects (`t = 11`).** Beacon and
  block (`t = 10`) share the same wire shape (no `s`, no `ip`,
  `subject_hash == block_hash`) but are cryptographically distinct
  because `t` is in the signed payload, a block bundle and a beacon
  bundle over the same underlying block have different signatures.
  Verify dispatches both through the same pipeline via the new
  `ptype.IsBlockLikeSubject` / `ProofBundle.IsBlockLike()` predicates;
  the report's Type row reads "Beacon" for `t=11`, "Block" for `t=10`.
- **`truestamp beacon {latest,list,get,by-hash}`**, read-only client
  for the Truestamp Beacons JSON:API (`GET /api/json/beacons/*`).
  Shared `--json` / `--hash-only` / `--silent` flags, client-side
  UUIDv7 and 64-hex validation before the network round-trip, and
  typed sentinel errors (`Unauthorized`, `NotFound`, `BadRequest`,
  `RateLimited`, `Server`) that preserve the server's JSON:API error
  envelope. `truestamp beacon` alone defaults to `latest`.
- **`truestamp download --type`** extended to the full six-value
  enum matching the server's strict `/proof/generate` contract:
  `item | entropy_nist | entropy_stellar | entropy_bitcoin | block | beacon`.
  No `auto`, no bare `entropy`. Smart default from id shape: a ULID
  id defaults to `--type item` (the only unambiguous case); a UUIDv7
  id without `--type` fails fast listing the five valid choices,
  since the server cannot infer the subtype from id alone. Downloaded
  filenames use the `truestamp-<stem>-<id>.<ext>` convention with
  hyphenated stems (`truestamp-entropy-nist-<id>.json`) while the
  wire value stays underscored to match the server enum.
- **`truestamp verify --type`**, assert the expected subject type
  locally and remotely, defending against swapped-file confused-deputy
  scenarios (block and beacon are wire-identical apart from the `t`
  byte, so both verify cleanly on their own). Local mode surfaces a
  mismatch as a "Subject Type" failure step in the report. Remote
  mode forwards the value to the server's `/proof/verify type` arg;
  the server rejects with HTTP 4xx + `meta.code=subject_type_mismatch`
  if the posted bundle's `t` disagrees. When `--type` is omitted the
  CLI infers it from the input filename / URL basename using the
  download convention (`truestamp-beacon-019d…json` → beacon), prints
  a faint stderr hint so the inference is traceable in transcripts,
  and lets an explicit `--type` override. Inference goes through a
  dedicated fuzz target (`FuzzInferTypeFromFilename`) with a 20-seed
  corpus.
- **Live entropy-source consistency checks.** The Entropy Source
  verification step now contacts the canonical upstream source for
  each subject type and byte-compares the bundle's stored value:
  - NIST Beacon (`t=30`), `beacon.nist.gov/beacon/2.0/chain/{c}/pulse/{p}`,
    compare `outputValue` and `timeStamp`.
  - Stellar ledger (`t=31`), Horizon `/ledgers/{seq}` on the network
    derived from the bundle's Stellar commitment; compare `hash` and
    `closed_at`.
  - Bitcoin block (`t=32`), `blockstream.info/api/block/{hash}` pinned
    to mainnet (the authoritative public-randomness source, even in
    dev deployments that commit to regtest/testnet); compare `height`
    and `time`.
  Skipped under `--skip-external`.
- **Dual Details + Verify URLs on every post-action card** (beacon,
  download, create, and the verify report's Proof section). URL shape
  comes from the shared `ui.SubjectDetailURL` / `ui.SubjectVerifyURL`
  / `ui.BeaconDetailURL` / `ui.BeaconVerifyURL` helpers, routed
  through one `publicWebBase` that strips a trailing `/api/json`.
  URLs render unconditionally, localhost, 127.0.0.1, and plain-http
  hosts too, so the links are visible when developing against a
  local server.
- `internal/beacons`, HTTP client for the Beacons JSON:API (Latest /
  List / Get / ByHash) with typed errors, 429 `Retry-After` surfacing,
  and a fuzz suite over the parser + UUIDv7 / 64-hex validators.

### Changed
- **Homegrown semver parser replaced with `golang.org/x/mod/semver`**
  (the same package `go mod` uses). ~100 lines of parser + comparator
  deleted; pre-release identifier comparison (numeric vs alphanumeric,
  shortest-prefix rules from SemVer §11) now comes from battle-tested
  upstream code. Public API (`Semver`, `ParseSemver`, `Compare`,
  `Display`, `IsPreRelease`) is preserved. `go.mod` gains a direct
  `golang.org/x/mod` dependency, already transitive, so effectively
  zero footprint growth in real-world installs.
- **Upgrade-check no longer mis-ranks git-describe dev builds.** A
  locally-built `0.5.0-4-g356ee75-dirty` binary is conceptually
  4 commits AHEAD of v0.5.0, but SemVer §11 ranks it as a pre-release
  BELOW the tag. Two concrete fixes: new
  `selfupgrade.IsGitDescribeDev` predicate regex-detects the
  `<N>-g<SHA>[-dirty]` shape (accepts bare post-tag and post-release
  suffixes, rejects plain pre-releases like `rc.1`); new
  `selfupgrade.UpgradeAvailable` delegates to the normal comparator
  but compares MAJOR.MINOR.PATCH cores only for dev builds, so
  `0.5.0-4-g...-dirty → v0.5.0` reports no upgrade (would downgrade)
  while → v0.5.1 / v0.6.0 / v1.0.0 still does. Both `truestamp
  upgrade --check` and the passive upgrade-check nag now use this
  predicate.
- **Narrow-TTY layout fix.** `lipgloss.JoinVertical(Left, …)` pads
  every line to the widest line across all inputs; one over-wide
  section pushed every other row past the terminal width, which the
  terminal then hard-wrapped, producing phantom blank lines after
  every table row. Switched to `strings.Join(…, "\n")` at six call
  sites (`internal/verify/presenter.go`, `cmd/config.go`,
  `cmd/beacon.go`, `cmd/beacon_list.go`, `cmd/create.go`,
  `cmd/download.go`). Each site carries a comment pointing back to
  the root-cause note.
- **Tight vertical spacing across every card.** `lipgloss.HiddenBorder()`
  emits invisible top/bottom border rows that stack with explicit
  `""` separators in `strings.Join`, doubling the apparent gap
  between a section header and its first row. New
  `ui.CompactTable()` helper returns a table with `HiddenBorder`
  plus `BorderTop/Bottom/Left/Right(false)`, content is flush to
  whatever comes before and after, and callers control inter-section
  spacing explicitly. Applied at 16 call sites across `cmd/` and
  `internal/verify/presenter.go`.
- **Full-hash display everywhere.** Removed `truncateHash()` and its
  seven call sites in `internal/verify/presenter.go`; diagnostic
  contexts (hash-mismatch diffs, entropy-source mismatch, Bitcoin
  fetch/height errors) now emit the full 64-char hex. Two different
  hashes sharing prefix + suffix used to read as visually identical
 , no longer. Commitments section already did, so this is the
  convergence pass. `cmd/beacon_list.go` also drops its local
  `truncateHashShort` in favour of TTY-aware width logic.
- **Centralized timestamp truncation.** Promoted the package-local
  `verify.truncateToSecond()` to exported `ui.TruncateToSecond()`,
  applied at every human-display site (beacon list TIMESTAMP column,
  beacon card, verify report Timeline section). `--json` output and
  timestamp-extraction sites (`convert time`, `convert id`) keep full
  microsecond precision; `verify` Stellar `closed_at` / Bitcoin `time`
  mismatch errors keep full precision so a sub-second diff isn't
  masked.
- **Stellar `net` strict.** Only `"testnet"` and `"public"` accepted
 , the previous tolerance of other values is gone.
- **Legacy `s.kid == b.kid` equality check removed.** Legitimate key
  rotation can produce divergent kids; subject-kid tampering is
  still detected because `kid` is an input to the 0x13 / 0x23
  composite hash.
- Verify report groups renamed to match the authoritative spec:
  Subject Data, Block Hash, Epoch Proof, the id-ordering group,
  Entropy Source.
- Subject-card URL rows now render as rows of the SAME table as
  labels (Details / Verify inherit the right-aligned-label column),
  and the `→` arrow between label and URL was dropped as redundant
  visual noise.
- CBOR parser now accepts `t ∈ {10, 11}` for no-`s` / no-`ip` proofs
  matching the JSON parser. Marshaller emits no `s` / `ip` for both.

### Removed
- `--type auto` and bare `--type entropy` on `download`, rejected
  client-side before any I/O. The server's strict six-value enum is
  the contract.
- Old `s.src` string discriminator. All callers branch on the `t`
  integer exclusively.

### Security
- Build pulls `golang.org/x/mod` direct; `task vuln-check` clean.
- Dependabot: `github-actions` group updates ([#4](https://github.com/truestamp/truestamp-cli/pull/4)).

## [0.5.0] - 2026-04-21

### Added
- Five new pipe-friendly sub-commands that replace the ad-hoc external
  tool chain (`sha256sum`, `shasum`, `xxd`, `base64`, `jq`, `date`)
  with built-ins that behave identically across macOS, Linux, BSD,
  WSL, and Git-Bash on Windows:
  - `truestamp hash`, SHA-2 / SHA-3 / BLAKE2 / MD5 / SHA-1 digests
    for files, stdin, URLs, or a picked file. Default output is
    byte-identical to GNU coreutils' `sha256sum` (including the
    standard `\`-escaping for filenames with newlines/backslashes).
    `--style bsd` matches `shasum --tag`; `--style bare` is
    digest-only. Legacy algorithms (MD5, SHA-1) emit a one-line
    stderr warning unless `--json` or `--silent` is set. Supports
    `--prefix 0xNN` (prepend a single domain-separation byte before
    hashing) and `--jcs` (apply RFC 8785 canonicalization first), so
    the Truestamp claims-hash intermediate is a one-liner:
    `truestamp hash --prefix 0x11 --jcs -a sha256 --style bare < claims.json`.
  - `truestamp encode` and `truestamp decode`, byte-encoding
    conversions among `hex`, `base64`, `base64url`, and `binary`,
    with strict cross-encoding-alphabet rejection. Both support
    text-to-text conversion via `--from`/`--to`.
  - `truestamp jcs`, apply RFC 8785 JSON Canonicalization to the
    input. Pipes directly into `truestamp hash` for hashing
    pipelines; `truestamp hash --jcs` is the shortcut.
  - `truestamp convert`, umbrella for domain-specific conversions:
    - `convert time`, parse and re-format timestamps across zones
      and Unix formats (auto / rfc3339 / unix-{s,ms,us,ns}, IANA
      zones, Go time layouts as `--format`).
    - `convert proof`, switch a proof bundle between JSON and CBOR
      wire formats. CBOR output uses RFC 8949 §4.2 core
      deterministic encoding and prepends the self-describing tag
      55799 so `truestamp verify` auto-detects the format.
    - `convert id`, extract the embedded millisecond timestamp
      from a ULID (item IDs) or UUIDv7 (block and entropy IDs).
      Auto-detects the type; supports `--to-zone` for display.
    - `convert keyid`, derive the 4-byte Truestamp `kid`
      fingerprint (`truncate4(SHA256(0x51 || pubkey))`) from an
      Ed25519 public key in hex, base64, or base64url.
    - `convert merkle`, decode a compact base64url Merkle proof
      (`ip` / `ep` fields) into a human-readable sibling list with
      position + hash per step.
- `internal/inputsrc`, shared six-mode input resolver (positional,
  `--file [path]`, `--file` picker, `--url [url]`, `--url` prompt,
  stdin pipe). Used uniformly by `verify`, `create`, and every new
  sub-command. `pflag` `NoOptDefVal` sentinels are now readable
  `(pick)` / `(prompt)` strings so `--help` renders cleanly; `-`
  as a positional is accepted as the Unix-standard stdin alias.
- `internal/encoding`, RFC 4648 hex/base64/base64url round-trip with
  tolerance for trailing whitespace and rejection of mismatched
  alphabets.
- `internal/hashing`, 14-algorithm registry built on `crypto/{md5,
  sha1,sha256,sha512}` + `golang.org/x/crypto/{sha3,blake2b,blake2s}`,
  streaming `Compute`, and `sha256sum` / `shasum --tag` output
  formatters with proper filename escaping.
- `ProofBundle.MarshalCBOR` on `internal/proof`, deterministic CBOR
  encoding (RFC 8949 §4.2) with the 0xd9d9f7 self-describing tag.
  Byte-valued fields (`pk`, `sig`, hashes, epoch/inclusion proofs)
  are re-encoded as CBOR major-type-2 byte strings per an explicit
  per-field policy; round-trips stabilize on the second pass.
- `[hash]` and `[convert]` config sections in
  `~/.config/truestamp/config.toml`, plus matching env-var overrides
  (`TRUESTAMP_HASH_ALGORITHM`, `TRUESTAMP_HASH_ENCODING`,
  `TRUESTAMP_HASH_STYLE`, `TRUESTAMP_CONVERT_TIME_ZONE`).
- Comprehensive test infrastructure:
  - **59 fuzz targets** (`FuzzXxx`) across 13 packages covering every
    parser that touches attacker-controlled bytes. Seed corpus lives
    in `f.Add()` calls; `go test` replays them on every run. Active
    mutation via `task fuzz-deep` (default 15s per target, 59
    targets, ~320M inputs per full pass).
  - **20+ benchmarks** (`BenchmarkXxx`) on hot paths: hashing across
    all 14 algorithms (SHA-256 ~2.9 GB/s, BLAKE2b ~1.1 GB/s on M3
    Max), encoding round-trip, proof parse / marshal (JSON + CBOR),
    Merkle decode + verify, domain-prefixed hashing.
  - **9 golden-output snapshot tests**, `testdata/golden/` fixtures
    for `--help` output on root/verify/hash, `hash --list`, and JSON
    envelopes for `hash`, `encode`, and `convert {time,id,keyid}`.
    JSON is canonicalized before diffing so tests don't flake on
    Go's map-iteration order. Regenerate with
    `UPDATE_GOLDEN=1 go test ./cmd -run Golden`.
  - Coverage raised from 47.6% to 81.2% across 17 packages. Most
    packages are now >90%; the handful below that ceiling have
    structural reasons (interactive TTY, platform-specific Windows
    branches on a macOS/Linux runner, self-upgrade pipeline that
    needs a real release tarball + cosign binary).
- New Taskfile entry points:
  - `task test-coverage-full`, covers CLI subprocess runs too by
    building the binary with `-cover -coverpkg=./...` and routing
    its `GOCOVERDIR` through a task-controlled directory (works
    around `go test -cover` clobbering `GOCOVERDIR` in the test
    process's environment).
  - `task test-race`, full suite under the race detector; currently
    zero-finding.
  - `task bench` / `task bench-compare`, benchmarks with `-benchmem`
    and a `-count=5` baseline suitable for `benchstat` comparison.
  - `task fuzz` / `task fuzz-deep` / `task fuzz-list`.
  - `task lint`, `go vet` + `gofmt -l` + `staticcheck` + `gosec`
    with documented exclusions for CLI-standard patterns
    (user-specified file paths, supported-with-warning legacy
    hashes, Unix-standard file permissions, hard-coded subprocess
    names).
  - `task vuln-check`, `govulncheck` against `go.mod` and stdlib.
  - `task precommit-full`, strict pre-release gate (fmt + lint +
    test-race + fuzz seeds + vuln-check + build-all, ~3-5 min).
- `EXAMPLES.md`, new, ~800 lines. Per-sub-command tour with
  copy-pastable examples, ~15 pipeline recipes, `--json` + `jq`
  scripting patterns, CI conventions, and an offline/air-gapped
  usage section. Every example was exercised end-to-end against a
  live dev server to catch documentation drift. Linked prominently
  from the top of `README.md`.

### Changed
- Go toolchain pinned to **1.26.2** in both `.tool-versions` and
  `go.mod` (previously `latest`, which resolved to 1.26.1). See
  Security below. All other entries in `.tool-versions` are now
  explicitly version-pinned rather than tracking `latest` to avoid
  silent drift.
- `task precommit` slimmed to a **fast** hot-cache pass, `fmt` +
  `lint` + `test` + `build` (single-platform). ~2 s hot, ~8 s cold.
  Fuzz seed replay happens automatically as part of `task test` so
  no separate fuzz step is needed here. The comprehensive gate
  (race, active fuzz, vuln-check, cross-compile) lives in
  `precommit-full` and is intended for PR/release boundaries.
- `cmd/verify.go` and `cmd/create.go` now consume the shared
  `internal/inputsrc` resolver; the old duplicated six-mode input
  logic in each command is gone.
- `hash --style bare` now unconditionally omits the filename column
  (previously only did so when `--no-filename` was also passed,
  making `bare` accidentally byte-identical to `gnu` when a filename
  was available). The three styles now produce three distinct
  shapes:
  - `gnu`, `<hex>  <filename>` (sha256sum-compatible)
  - `bsd`, `<ALGO> (<filename>) = <hex>` (shasum --tag)
  - `bare`, `<hex>` (digest only, always)
- `internal/config.ConfigDir` and `internal/upgradecheck.cacheDir`
  split into `*_unix.go` / `*_windows.go` via build tags so each
  platform's branch is counted for coverage only on the platform
  where it can execute.
- `ProofBundle.MarshalJSON` now writes `ts`, `pk`, `sig`, `s`, `b`,
  `ip`, `cx` in a stable map, with `encoding/json`'s alphabetical
  key ordering this yields a canonical JSON form suitable for
  round-trip comparisons against JCS.
- `CONTRIBUTING.md` significantly expanded with a "When to run which
  task" table covering every Taskfile entry point, their durations,
  and recommended usage. The `Tests` section is now broken out by
  category (unit/integration, golden snapshots, fuzz, bench, race,
  coverage, lint, vuln-check) with guidance on what kind of test to
  add when.
- `CLAUDE.md` updated with new package structure entries, the
  deterministic-CBOR policy, the shared inputsrc pattern, and a
  note on the 59-target fuzz coverage.

### Security
- `golang.org/x/crypto` (already an indirect dependency) promoted to
  direct; used for SHA-3 and BLAKE2 implementations in
  `internal/hashing`. `task vuln-check` after the bump is clean.
- Go toolchain bump to 1.26.2 eliminates **six standard-library
  vulnerabilities** flagged by `govulncheck` in 1.26.1: five in
  `crypto/x509` (various certificate-parsing issues reachable via
  `io.Copy` through our hash-streaming path, though not exploitable
  through the CLI's actual call graph) and one XSS-class bug in
  `html/template` (reachable from `fmt.Fprintln` → `template.Error`,
  again not exploitable from the CLI's call graph but eliminated on
  principle). `task vuln-check` now reports zero findings.

### Fixed
- One real `staticcheck` finding addressed: an unused variable
  assignment in `cmd/coverage_extra_test.go` that the prior test
  suite never caught.

## [0.4.0] - 2026-04-17

### Added
- New `truestamp auth` parent command with `login`, `logout`, and
  `status` subcommands for managing the API key stored in
  `~/.config/truestamp/config.toml`.
  - `truestamp auth login` prints the web app's API-keys URL (derived
    from the configured `api_url`, so a local `http://localhost:4000/api/json`
    maps to `http://localhost:4000/api-keys`) and prompts for the key
    via a hidden-input field (`huh.EchoModePassword`). There is
    intentionally no `--api-key` flag; the key must be pasted into the
    prompt. The help text and on-screen hint both instruct the user to
    **create and copy a new key**, Truestamp does not allow re-copying
    existing keys after initial creation. The resulting config file is
    written with 0600 permissions.
  - `truestamp auth logout` confirms via an interactive `huh.Confirm`
    and clears `api_key` in the config (fast no-op when no key is set).
  - `truestamp auth status` is an always-online command: it renders a
    table of the resolved config (config path, API URL, probe URL,
    masked key, team in scope) and then calls
    `GET {api_url}/users?page[limit]=1&fields[user]=email,first_name,last_name,full_name`
    with `Authorization: Bearer <key>` (and `tenant: <team>` when a
    team is configured). On 2xx, the success banner shows
    `Authenticated as <full name> <email>`. When a team is configured,
    `auth status` additionally calls
    `GET {api_url}/teams/{id}?fields[team]=name,personal` to resolve
    and display the team's friendly name alongside its id
    (e.g. `Team: Acme Corp  [team_42]`). A 401/403 on the user probe
    is reported as "API key rejected by the server"; a 401/403/404 on
    the team probe is reported as "Team <id> is not accessible",
    both exit 1, as does any transport-level failure. No offline mode
    is offered.
- New `internal/config.SetAPIKey` helper persists the API key to the
  on-disk config. It edits the `api_key` line in the top-level TOML
  scope in place (preserving comments and other settings), creating
  the config from the embedded default when it does not yet exist,
  and tightens file permissions to 0600 because the file now holds a
  secret.

### Changed
- `CONTRIBUTING.md`'s "Cutting a release" section updated to match
  the actual release flow: GoReleaser opens a PR on
  `truestamp/homebrew-tap` (since 0.3.0) and a follow-up workflow
  step auto-merges it (since 0.3.3). The `HOMEBREW_TAP_GITHUB_TOKEN`
  PAT scope list now correctly includes `Pull requests: Read and
  write` (CHANGELOG 0.3.0 had the right value but CONTRIBUTING had
  not been updated). Added a prerequisite to enable the
  `Allow auto-merge` repo setting on `truestamp/homebrew-tap`.
  Watch-the-release checks now verify the tap PR auto-merged
  rather than assuming a direct push. Partial-failure recipes now
  call out auto-merge failures (soft-fail under
  `continue-on-error: true`) as a distinct, recoverable mode.
- `CONTRIBUTING.md` development-setup now lists `caddy` alongside
  the other tools `mise install` bootstraps (added in 0.3.1 for the
  `task docs-serve` workflow).

## [0.3.3] - 2026-04-16

### Changed
- Release workflow now auto-merges the GoReleaser-generated PR on
  `truestamp/homebrew-tap` instead of requiring a manual click.
  Immediately after the `goreleaser release` step succeeds, a new
  step runs `gh pr merge --auto --merge --delete-branch` against the
  `goreleaser-<version>` branch using the existing
  `HOMEBREW_TAP_GITHUB_TOKEN` PAT. The step is `continue-on-error`
  so that a merge failure (conflict, rate limit, etc.) doesn't mask
  an otherwise-successful release, the tap PR can always be merged
  manually. Addresses the friction of having two open cask PRs
  stacking up during rapid back-to-back releases (see
  truestamp/homebrew-tap#3 and #4 for the last instance where PR #3
  blocked PR #4 with a conflict).
- Release workflow now requests `pull-requests: write` permission in
  addition to `contents: write`, `id-token: write`, and
  `attestations: write`. The auto-merge step uses the fine-grained
  `HOMEBREW_TAP_GITHUB_TOKEN` PAT, so the workflow permission is
  belt-and-braces and does not grant the default `GITHUB_TOKEN` any
  additional reach into `truestamp-cli` itself beyond its own PRs.

### Fixed
- Version strings in `truestamp upgrade` output now render with a
  consistent style regardless of whether the source is a ldflags-
  injected build version (no `v` prefix) or a GitHub release tag
  (`v` prefix). Previously the "from" and "to" sides of the upgrade
  line, e.g. `0.3.1 → v0.3.2`, could mix prefixes. A new
  `selfupgrade.Display()` helper strips any leading `v` and is used
  everywhere user-facing version strings are printed (check output,
  confirmation prompt, success line, "already at" message, pre-release
  notices, and the passive once-per-day "new version available"
  notice on stderr). The `--version` flag in help text still references
  tags with the `v` prefix to match what users see on the GitHub
  Releases page.

## [0.3.2] - 2026-04-16

### Added
- Retroactive 0.3.1 entry in this CHANGELOG documenting the
  `truestamp upgrade` subcommand that shipped in that release. No
  functional changes in 0.3.2 itself; this release is primarily a
  smoke test of the new in-place upgrade flow introduced in 0.3.1
  (download archive, verify SHA-256, verify cosign bundle, atomic
  replace, darwin quarantine clear).

## [0.3.1] - 2026-04-16

### Added
- `truestamp upgrade` subcommand with install-method detection.
  Homebrew installs print `brew upgrade --cask truestamp/tap/truestamp-cli`,
  `go install` binaries print `go install github.com/truestamp/truestamp-cli/cmd/truestamp@latest`,
  and install.sh / manual installs perform a native-Go in-place
  upgrade that mirrors `docs/install.sh`: download tarball, verify
  SHA-256 (mandatory, pure Go), verify cosign bundle (best-effort via
  shell-out to `cosign` when on `PATH`; required when
  `TRUESTAMP_REQUIRE_COSIGN=1`), extract, atomic replace with
  `.bak.<rfc3339>` backup, clear the macOS quarantine xattr. A
  7-day-old-backup prune runs on every successful upgrade.
- `--check` flag on `upgrade`, report status without installing.
  Exit codes: `0` up-to-date, `1` upgrade available, `2` network
  error, `3` latest release is a pre-release.
- `--yes` and `--version <tag>` flags on `upgrade` for non-interactive
  and pinned upgrades. Passing `--version` is the opt-in path for
  installing pre-release tags; without it, pre-releases are refused.
- Pre-release defense is two-layer: GitHub's `/releases/latest`
  endpoint already filters releases flagged `prerelease: true`, and
  our Go code additionally rejects any resolved tag with a semver
  pre-release suffix (e.g. `v1.0.0-rc.1`) unless `--version` was
  passed explicitly.
- Passive "new version available" notice on stderr, emitted at most
  once per 24 hours (cached at
  `$XDG_CACHE_HOME/truestamp/upgrade-check.json`). Suppressed when
  stderr is not a TTY, when the running binary is a `dev` build, when
  the resolved latest is a pre-release, and under any of seven CI env
  vars (`CI`, `GITHUB_ACTIONS`, `GITLAB_CI`, `CIRCLECI`, `BUILDKITE`,
  `JENKINS_HOME`, `TF_BUILD`).
- `--no-upgrade-check` persistent flag and `TRUESTAMP_NO_UPGRADE_CHECK`
  env var to opt out of the passive notice.
- New `install` line in `truestamp version` output showing the
  detected install method.
- `docs-serve` Taskfile task,
  `mise exec -- caddy file-server --listen :8080 --root docs`,
  for previewing `docs/index.html` and testing `docs/install.sh`
  changes locally before they reach `get.truestamp.com`.
- `caddy` entry in `.tool-versions` so `mise install` bootstraps the
  binary used by `task docs-serve` via the Aqua backend
  (`caddyserver/caddy`).
- New internal packages:
  - `internal/install`, classify the running binary by resolved
    executable path plus `runtime/debug.BuildInfo`. `sameDir`
    resolves symlinks so `/tmp → /private/tmp` and other macOS
    symlinked prefixes classify correctly.
  - `internal/selfupgrade`, orchestrator plus SemVer,
    GitHub Releases client, SHA-256 + cosign verification, tar.gz
    extraction with path-traversal rejection, and Unix/Windows
    atomic-replace implementations.
  - `internal/upgradecheck`, passive check runner with JSON cache
    and all suppression rules.
- `DownloadCtx` and `DownloadBytesCtx` helpers in `internal/httpclient`
  (bounded, context-aware). `DownloadCtx` streams to disk with a
  200 MB default cap.
- Test suite additions: 111 total passing cases across the touched
  packages, path-heuristic coverage for all four install methods, a
  regression test for the `sameDir` symlink bug, httptest-stubbed
  `selfupgrade.Check()` tests locking in both layers of the
  pre-release defense, tar-extraction path-traversal rejection, all
  `Disabled()` suppression rules, cache round-trip, and
  `cmd/upgrade`'s routing + `readYes` + exit-code unwrapping.

### Changed
- `truestamp version` now includes a new `install` line reporting
  the detected install method (`homebrew`, `go install`,
  `install.sh`, or `unknown`).
- Root command's `Execute()` now recognises the internal
  `exitCodeErr` sentinel so `upgrade --check` can exit with a
  specific non-zero code without cobra printing an error line.

### Notes
- Windows is print-only for `upgrade` in this release,
  rename-running-exe-to-`.bak` is deferred to a future minor version.
  Windows users always get `go install …@latest` printed regardless
  of detected method.

## [0.3.0] - 2026-04-15

### Added
- Cosign keyless signing of every release's `checksums.txt`, published
  as `checksums.txt.sigstore` (Sigstore bundle format). Signing identity
  is the release workflow, the OIDC issuer is GitHub Actions, and the
  signing event is logged to the public Rekor transparency log.
- Per-archive SPDX JSON Software Bill of Materials (SBOM) generated by
  syft and attached to each GitHub Release.
- SLSA build-provenance attestation for `checksums.txt` via
  `actions/attest-build-provenance`, queryable with
  `gh attestation verify`.
- `docs/install.sh` now performs best-effort Cosign signature
  verification of `checksums.txt` when `cosign` is on `PATH`, and
  refuses to install when `TRUESTAMP_REQUIRE_COSIGN=1` is set and
  verification fails or the bundle is missing.
- `--help` / `-h` flag on `docs/install.sh` so
  `curl … | sh -s -- --help` prints the env-var reference.
- `docs/install.test.sh` end-to-end installer smoke test, wired into
  CI alongside shellcheck.
- `govulncheck` step in CI catches Go stdlib and dependency
  vulnerabilities on every push.
- `SECURITY.md`, `CONTRIBUTING.md`, and `CODE_OF_CONDUCT.md`.
- README sections for verifying a download, pinning a specific
  version, config-file permissions, and exit codes.
- Package-level godoc on every `internal/*` package.
- `cmd/timestamp_test.go` table-driven tests for the new
  `--timestamp` ISO 8601 validator.
- `cosign`, `shellcheck`, and `syft` to `.tool-versions` so
  `mise install` bootstraps every tool the repo uses.
- `-buildvcs=true` build flag so `go version -m` on the released
  binary reports the source commit.

### Changed
- Homebrew cask updates now land via a pull request to
  `truestamp/homebrew-tap` instead of a direct push to `main`,
  reducing the blast radius of the publish token.
- `--timestamp` values are validated locally and normalised to UTC
  RFC 3339 before being sent to the API, rejecting bad inputs with a
  clear local error.
- Every `uses:` reference in the GitHub Actions workflows is pinned to
  a full commit SHA with a version comment for Dependabot.
- `cmd/verify.go` no longer calls `os.Exit`; failures propagate as
  errors. A silent-mode sentinel keeps `verify --silent` exit-code 1
  without producing any output.
- Duplicate file-picker and table-style helpers in `cmd/` consolidated
  into `internal/ui` (`PickFile`, `LabelValueStyleFunc`).
- HTTP calls now accept a `context.Context` end to end, plumbed from
  each Cobra `cmd.Context()`.
- Contributor-facing content moved out of `README.md` into
  `CONTRIBUTING.md`; the README is now focused on install and use.

### Fixed
- Removed an unreachable init-time `panic` in `internal/proof/binary.go`
  that could only fire for an impossible CBOR option combination.
- Replaced the `":pick"` / `":prompt"` flag sentinels with NUL-byte
  values so that a filename like `:pick` can never collide with the
  picker trigger.

### Security
- All release artifacts now have a cryptographically verifiable chain
  of custody: signed Sigstore bundle → `checksums.txt` SHA-256 →
  platform archives. Tampering anywhere in that chain is detected.
- The `HOMEBREW_TAP_GITHUB_TOKEN` PAT is expected to be fine-grained,
  scoped to `truestamp/homebrew-tap` only, with
  `Contents: Read and write` + `Pull requests: Read and write`. The
  previous classic-PAT guidance has been corrected.

## [0.2.0] - 2026-04-15

### Added
- Curl-bash installer hosted at `https://get.truestamp.com/install.sh` for
  macOS and Linux, amd64 and arm64. Detects OS/architecture, resolves the
  latest GitHub release (or a pinned tag via `TRUESTAMP_VERSION=vX.Y.Z`),
  verifies SHA-256 against the release `checksums.txt`, installs to
  `/usr/local/bin` or `$HOME/.local/bin`, and clears the macOS quarantine
  attribute so the binary runs without a Gatekeeper dialog.
- Terminal-themed landing page at `https://get.truestamp.com` with plain
  green-on-black monospace install instructions.
- `shellcheck` step in CI to keep `docs/install.sh` portable POSIX sh.
- SPDX-style `Copyright (c) 2019-2026 Truestamp, Inc.` +
  `SPDX-License-Identifier: MIT` header on all 48 Go source files under
  `cmd/` and `internal/`.
- Copyright footer in `README.md` and the `get.truestamp.com` landing
  page.

### Changed
- Updated `truestamp --help` footer copyright start year from 2019 to
  2021 to match the repository LICENSE file.

## [0.1.0] - 2026-04-14

### Added
- First release of the Go rewrite of the Truestamp CLI.
- `truestamp verify`, end-to-end proof bundle verification including signing key
  resolution against the published keyring, RFC 6962 Merkle inclusion proof,
  Ed25519 signature verification, Stellar Horizon and Bitcoin Blockstream
  external commitment checks, and temporal ordering.
- `truestamp config path|show|init` for managing the TOML config file at
  `~/.config/truestamp/config.toml`.
- `truestamp version` detailed build/runtime info and `--version` one-liner.
- `truestamp completion` for bash, zsh, and fish shells.
- Config resolution order: defaults → config file → env vars (`TRUESTAMP_*`) → flags.
- Output modes: normal, silent (`-s`), JSON (`--json`), verbose, debug.
- Selective skip flags: `--skip-external`, `--skip-signatures`.
- Input modes: positional path or URL, `--file`, `--url`, interactive pickers, stdin pipe.
- Distribution channels: Homebrew (`brew install truestamp/tap/truestamp-cli`),
  `go install github.com/truestamp/truestamp-cli@latest`, and direct binary
  downloads from GitHub Releases for darwin/linux/windows × amd64/arm64.

### Removed
- The prior TypeScript/Deno CLI that previously occupied this repository at
  versions through v1.1.0. Those releases and tags have been removed. This
  v0.1.0 is the first release of a standalone Go codebase; the two share
  nothing beyond the repository name.

[Unreleased]: https://github.com/truestamp/truestamp-cli/compare/v0.22.0...HEAD
[0.22.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.22.0
[0.21.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.21.0
[0.20.2]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.20.2
[0.20.1]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.20.1
[0.20.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.20.0
[0.19.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.19.0
[0.18.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.18.0
[0.17.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.17.0
[0.16.1]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.16.1
[0.16.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.16.0
[0.15.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.15.0
[0.14.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.14.0
[0.13.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.13.0
[0.12.1]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.12.1
[0.12.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.12.0
[0.11.1]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.11.1
[0.11.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.11.0
[0.10.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.10.0
[0.9.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.9.0
[0.8.2]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.8.2
[0.8.1]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.8.1
[0.8.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.8.0
[0.7.1]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.7.1
[0.7.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.7.0
[0.6.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.6.0
[0.5.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.5.0
[0.4.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.4.0
[0.3.3]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.3.3
[0.3.2]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.3.2
[0.3.1]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.3.1
[0.3.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.3.0
[0.2.0]: https://github.com/truestamp/truestamp-cli/releases/tag/v0.2.0
