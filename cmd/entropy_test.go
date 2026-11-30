// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package cmd

import (
	"encoding/json/v2"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	testEntropyStellarID   = "01a07342-b988-7b3a-a707-8b1653bf175c"
	testEntropyNISTID      = "01a07335-b8fe-7ef2-856c-c9b4eca99850"
	testEntropyStellarHash = "4142459a2859a57a5e5d6540579b977215d6329110adc0a890fdce6f05054f2d"
	testEntropyNISTHash    = "5c5bc094d727186afce57af677ca17738f7ae1339be408a58c9b4ed02661eb5e"
	testEntropyDrandID     = "01a0db69-0c1e-7a55-9d2b-3f1e5c6a7b80"
	testEntropyDrandHash   = "9a3f0c6e2b7d41e8a5c9f0b1d2e3a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5"
	testEntropyDrandSig    = "8d1c3a5e7f9b2d4c6e8a0b1c3d5e7f9a2b4c6d8e0f1a3b5c7d9e1f2a4b6c8d0e1f3a5b7c9d1e3f5a7b9c0d2e4f6a8b0c"
)

// testDrandObservation is a drand observation as the server's JSON:API
// serves it: source entropy_drand, a drand network (mainnet, the quicknet
// chain), captured by http_poll, and the round's number and the hex of its
// signature as its entropy, the payload DrandAdapter stores
// (lib/truestamp/entropy/adapters/drand_adapter.ex of truestamp-v2).
func testDrandObservation() string {
	return `{"type":"entropy_observation","id":"` + testEntropyDrandID + `","attributes":{"source":"entropy_drand",
	  "network":"mainnet","state":"committed","entropy_hash":"` + testEntropyDrandHash + `",
	  "observation_hash":"0b5e2d7c4a9f1e3b6d8c0a2e4f6b8d0c2e4a6c8e0b2d4f6a8c0e2b4d6f8a0c2e","capture_method":"http_poll",
	  "source_published_at":"2026-09-05T20:29:06.000000Z","inserted_at":"2026-09-05T20:29:06.412907Z",
	  "block_id":null,"entropy":{"round":24173453,"signature":"` + testEntropyDrandSig + `"}},
	  "relationships":{"block":{"links":{},"meta":{}}},
	  "links":{"self":"http://localhost/api/json/entropy_observations/` + testEntropyDrandID + `"},"meta":{}}`
}

// testObservation is an entropy observation as the server's JSON:API
// serves it: a resource object whose attributes are exactly the public
// attributes of Truestamp.Entropy.EntropyObservation (in
// lib/truestamp/entropy/entropy_observation.ex of truestamp-v2), with no
// signature, signing_key_id, metadata or metadata_hash
// (test/truestamp_web/record_fields_surfaces_test.exs there), and network
// null for NIST, which has none.
func testObservation(id, source, hash string) string {
	network := `null`
	if source == "entropy_stellar" {
		network = `"public"`
	}
	return `{"type":"entropy_observation","id":"` + id + `","attributes":{"source":"` + source + `",
	  "network":` + network + `,"state":"committed","entropy_hash":"` + hash + `",
	  "observation_hash":"812c6486dd17951b3cc4e091530a685b98488b1ffdddab08c867b84d5bc2172d","capture_method":"http_sse",
	  "source_published_at":"2026-09-05T20:29:07.000000Z","inserted_at":"2026-09-05T20:29:07.848738Z",
	  "block_id":null,"entropy":{"closed_at":"2026-09-05T20:29:07Z","sequence":4523312,"pulse":{"pulseIndex":1928582}}},
	  "relationships":{"block":{"links":{},"meta":{}}},
	  "links":{"self":"http://localhost/api/json/entropy_observations/` + id + `"},"meta":{}}`
}

// entropyServer is a mock of the two entropy routes that records what the
// CLI asked for, so tests assert on the request as well as the rendering.
type entropyServer struct {
	*httptest.Server
	mu        sync.Mutex
	lastQuery url.Values
	hits      int
}

func (s *entropyServer) query() url.Values {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastQuery
}

func (s *entropyServer) requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits
}

func startEntropyServer(t *testing.T) *entropyServer {
	t.Helper()
	s := &entropyServer{}
	stellar := testObservation(testEntropyStellarID, "entropy_stellar", testEntropyStellarHash)
	nist := testObservation(testEntropyNISTID, "entropy_nist", testEntropyNISTHash)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/json/entropy_observations/", func(w http.ResponseWriter, r *http.Request) {
		requireBearer(t, r)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		switch strings.TrimPrefix(r.URL.Path, "/api/json/entropy_observations/") {
		case testEntropyStellarID:
			_, _ = w.Write([]byte(`{"data":` + stellar + `}`))
		case testEntropyNISTID:
			_, _ = w.Write([]byte(`{"data":` + nist + `}`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errors":[{"status":"404","title":"Not Found","detail":"no such observation"}]}`))
		}
	})
	mux.HandleFunc("/api/json/entropy_observations", func(w http.ResponseWriter, r *http.Request) {
		requireBearer(t, r)
		w.Header().Set("Content-Type", "application/vnd.api+json")
		q := r.URL.Query()
		var rows []string
		switch {
		case q.Get("filter[entropy_hash]") == testEntropyStellarHash:
			rows = []string{stellar}
		case q.Has("filter[entropy_hash]"):
			rows = nil
		case q.Get("filter[source]") == "entropy_nist":
			// A short filtered collection: one row, no next, yet the server
			// still echoes its cap in meta.page.limit.
			_, _ = w.Write([]byte(`{"data":[` + nist + `],"links":{"next":null,"prev":null},"meta":{"page":{"limit":2}}}`))
			return
		case q.Get("filter[source]") == "entropy_stellar":
			rows = []string{stellar}
		case q.Get("filter[source]") == "entropy_drand":
			rows = []string{testDrandObservation()}
		case q.Get("page[after]") == "CURSOR1":
			// Page two forward: it can go back.
			_, _ = w.Write([]byte(`{"data":[` + nist + `],"links":{"prev":"http://` + r.Host +
				`/api/json/entropy_observations?page%5Bbefore%5D=CURSORB&page%5Blimit%5D=2&sort=-id"}}`))
			return
		case q.Get("page[before]") == "CURSORB":
			// Walking back from page two: page one, which can go back once more.
			_, _ = w.Write([]byte(`{"data":[` + stellar + `],"links":{"prev":"http://` + r.Host +
				`/api/json/entropy_observations?page%5Bbefore%5D=CURSORC&page%5Blimit%5D=2&sort=-id"}}`))
			return
		case q.Get("page[before]") == "CURSORC":
			rows = []string{nist}
		case q.Has("page[after]") || q.Has("page[before]"):
			// Anything else is not a cursor this listing issued.
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errors":[{"code":"invalid_keyset","status":"400","title":"InvalidKeyset","detail":"invalid keyset"}]}`))
			return
		default:
			rows = []string{stellar, nist}
			// The first page of the unfiltered listing continues: a next
			// link the CLI must lift the cursor out of.
			_, _ = w.Write([]byte(`{"data":[` + strings.Join(rows, ",") + `],"links":{"next":"http://` + r.Host +
				`/api/json/entropy_observations?page%5Bafter%5D=CURSOR1&page%5Blimit%5D=2&sort=-id"},"meta":{"page":{"total":593419,"limit":2}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"data":[` + strings.Join(rows, ",") + `]}`))
	})
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.lastQuery, s.hits = r.URL.Query(), s.hits+1
		s.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func TestCLI_Entropy_BareGroupPrintsHelp(t *testing.T) {
	stdout, _, exit := runCLI(t, "entropy")
	if exit != 0 || !strings.Contains(stdout, "Available Commands:") {
		t.Errorf("a bare group must print help and exit 0, got exit=%d\n%s", exit, stdout)
	}
}

func TestCLI_Entropy_Latest_JSON(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, stderr, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "latest", "--json")
	if exit != 0 {
		t.Fatalf("exit=%d\n%s", exit, stderr)
	}
	var got struct {
		ID      string         `json:"id"`
		Source  string         `json:"source"`
		Entropy map[string]any `json:"entropy"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, stdout)
	}
	if got.ID != testEntropyStellarID || got.Source != "entropy_stellar" {
		t.Errorf("wrong observation: %+v", got)
	}
	if !strings.Contains(stdout, `"sequence": 4523312`) {
		t.Errorf("the ledger sequence must round-trip as an integer, got:\n%s", stdout)
	}
	q := srv.query()
	if q.Get("sort") != "-id" || q.Get("page[limit]") != "1" || q.Has("filter[source]") {
		t.Errorf("latest must ask for the newest row across sources, asked %v", q)
	}
}

func TestCLI_Entropy_Latest_Source(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, _, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key",
		"entropy", "latest", "--source", "entropy_nist", "--json")
	if exit != 0 || !strings.Contains(stdout, testEntropyNISTID) {
		t.Fatalf("exit=%d\n%s", exit, stdout)
	}
	if srv.query().Get("filter[source]") != "entropy_nist" {
		t.Errorf("--source must become filter[source], asked %v", srv.query())
	}
}

// TestCLI_Entropy_Latest_Drand: drand is a source the server serves, so
// --source entropy_drand is sent as filter[source], and its card shows the
// short name, the network, the round and its whole signature under the
// server's own field names, and both links, the verify page typed
// entropy_drand. Mutants killed: entropy_drand left out of
// entropy.Sources (refused locally, no request); the drand detail path
// dropped from ui.subjectDetailPath (no Details row).
func TestCLI_Entropy_Latest_Drand(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, stderr, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key",
		"entropy", "latest", "--source", "entropy_drand")
	if exit != 0 {
		t.Fatalf("exit=%d stderr=%q", exit, stderr)
	}
	if srv.query().Get("filter[source]") != "entropy_drand" {
		t.Errorf("--source entropy_drand must become filter[source], asked %v", srv.query())
	}
	for _, want := range []string{"Entropy Observation", testEntropyDrandID, "Source", "drand", "Network", "mainnet",
		testEntropyDrandHash, "round", "24173453", "signature", testEntropyDrandSig,
		"/entropy/" + testEntropyDrandID, "/verify/entropy_drand/" + testEntropyDrandID} {
		if !strings.Contains(stdout, want) {
			t.Errorf("card missing %q:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "entropy_drand ") || strings.Contains(stdout, "Source  entropy_drand") {
		t.Errorf("the card names the source by its short name:\n%s", stdout)
	}
}

func TestCLI_Entropy_List_JSON(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, _, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--limit", "2", "--json")
	if exit != 0 {
		t.Fatalf("exit=%d", exit)
	}
	var got struct {
		Observations []map[string]any `json:"observations"`
		NextCursor   string           `json:"next_cursor"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil || len(got.Observations) != 2 {
		t.Fatalf("want two observations under the noun, got %v\n%s", err, stdout)
	}
	if got.NextCursor != "CURSOR1" {
		t.Errorf("next_cursor should be lifted from links.next, got %q", got.NextCursor)
	}
	if srv.query().Get("page[limit]") != "2" || srv.query().Get("sort") != "-id" {
		t.Errorf("asked %v", srv.query())
	}
}

// TestCLI_Entropy_List_MaxFollowsCursors pins R14: --max follows the
// cursor until the cap or the end, asks each page for no more rows than
// still wanted, and reports where it stopped.
func TestCLI_Entropy_List_MaxFollowsCursors(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, stderr, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key",
		"entropy", "list", "--limit", "2", "--max", "3", "--json")
	if exit != 0 {
		t.Fatalf("exit=%d\n%s", exit, stderr)
	}
	var got struct {
		Observations []map[string]any `json:"observations"`
		NextCursor   string           `json:"next_cursor"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	if len(got.Observations) != 3 || got.NextCursor != "" {
		t.Errorf("want 3 rows and no cursor left, got %d rows, cursor %q", len(got.Observations), got.NextCursor)
	}
	if srv.requests() != 2 {
		t.Errorf("two pages should cost two requests, saw %d", srv.requests())
	}
	q := srv.query()
	if q.Get("page[after]") != "CURSOR1" || q.Get("page[limit]") != "1" {
		t.Errorf("the second request should continue from the cursor and ask for only the one row still wanted, asked %v", q)
	}
	_, stderr, exit = runCLI(t, "--base-url", srv.URL, "entropy", "list", "--max", "0")
	if exit == 0 || !strings.Contains(stderr, "--max must be at least 1") {
		t.Errorf("--max 0 must be refused locally: exit=%d %q", exit, stderr)
	}
}

// TestCLI_Entropy_List_CountAndHint: --count carries the server's total
// into both renderings, and a page that continues says how.
func TestCLI_Entropy_List_CountAndHint(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, stderr, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--count")
	if exit != 0 {
		t.Fatalf("exit=%d", exit)
	}
	// The total is part of the listing and stays on stdout.
	if !strings.Contains(stdout, "(2 shown, 593,419 total)") {
		t.Errorf("text listing should show the total, got:\n%s", stdout)
	}
	// runCLI pipes both streams, so this asserts the pipeline guarantee:
	// guidance is suppressed entirely when stdout is not a terminal, on
	// BOTH streams. The cursor lines used to print to stdout regardless,
	// which put "More: --after ..." into every redirected listing. The
	// content and formatting of the block are covered in-process by
	// TestHintBlock_* in cmd/hints_test.go, which can open the TTY gate.
	for _, stream := range []struct{ name, body string }{{"stdout", stdout}, {"stderr", stderr}} {
		for _, marker := range []string{"More: --after", "Back: --before", "the server caps a page", "Hint:"} {
			if strings.Contains(stream.body, marker) {
				t.Errorf("piped %s must carry no guidance, found %q in:\n%s", stream.name, marker, stream.body)
			}
		}
	}
	if srv.query().Get("page[count]") != "true" {
		t.Errorf("--count must ask the server for the total, asked %v", srv.query())
	}
	stdout, _, _ = runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--count", "--json")
	if !strings.Contains(stdout, `"total": 593419`) {
		t.Errorf("--json should carry total under --count, got:\n%s", stdout)
	}
}

func TestCLI_Entropy_List_Text(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, _, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list")
	if exit != 0 {
		t.Fatalf("exit=%d", exit)
	}
	for _, want := range []string{"Entropy Observations (2)", "PUBLISHED", "SOURCE", "stellar", "nist", testEntropyStellarID} {
		if !strings.Contains(stdout, want) {
			t.Errorf("list should show %q, got:\n%s", want, stdout)
		}
	}
	if strings.Contains(stdout, "entropy_stellar") {
		t.Errorf("the SOURCE column should drop the entropy_ prefix, got:\n%s", stdout)
	}
}

// TestCLI_Entropy_BadSource_RefusedLocally pins two things: the vocabulary
// is the wire names, and the refusal happens before the credential gate
// and before any request.
func TestCLI_Entropy_BadSource_RefusedLocally(t *testing.T) {
	srv := startEntropyServer(t)
	_, stderr, exit := runCLI(t, "--base-url", srv.URL, "entropy", "list", "--source", "nist")
	if exit == 0 || !strings.Contains(stderr, "--source must be one of") || !strings.Contains(stderr, "entropy_nist") {
		t.Errorf("exit=%d stderr=%q", exit, stderr)
	}
	if srv.requests() != 0 {
		t.Errorf("a bad --source must not cost a request, server saw %d", srv.requests())
	}
}

func TestCLI_Entropy_Get_Card(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, _, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "get", testEntropyStellarID)
	if exit != 0 {
		t.Fatalf("exit=%d\n%s", exit, stdout)
	}
	for _, want := range []string{"Entropy Observation", testEntropyStellarID, "Source", "stellar", testEntropyStellarHash,
		"sequence", "4523312", "pulse.pulseIndex", "1928582", "/entropy/" + testEntropyStellarID, "/verify/entropy_stellar/" + testEntropyStellarID} {
		if !strings.Contains(stdout, want) {
			t.Errorf("card should show %q, got:\n%s", want, stdout)
		}
	}
}

// An observation is not signed: the card has no Signing Key row, and
// --json carries exactly the server's public attributes and nothing the
// server does not send. A Stellar observation has a network, shown as a
// Network row and a network key; a NIST one has none (the server sends
// network null), so it has neither. Mutants killed: the Signing Key row
// put back (the card's labels change); the Network row dropped (the
// Stellar labels change); the Network row's branch forced true (the
// NIST card gains a Network row); an Observation field for
// signing_key_id, signature, metadata or metadata_hash put back without
// omitempty (--json gains a key); the network field dropped (the Stellar
// --json loses one); omitempty dropped from the network tag (the NIST
// --json gains a network key).
func TestCLI_Entropy_Get_FollowsTheServersObservation(t *testing.T) {
	srv := startEntropyServer(t)
	for _, tc := range []struct {
		id         string
		wantLabels []string
		wantRow    []string
		wantKeys   []string
		wantNet    any
	}{
		{
			id: testEntropyStellarID,
			wantLabels: []string{"ID", "Source", "Network", "State", "Entropy", "Published", "Captured",
				"closed_at", "pulse.pulseIndex", "sequence", "Details", "Verify"},
			wantRow: []string{"Network", "public"},
			wantKeys: []string{"capture_method", "entropy", "entropy_hash", "id", "inserted_at", "network",
				"observation_hash", "source", "source_published_at", "state"},
			wantNet: "public",
		},
		{
			id: testEntropyNISTID,
			wantLabels: []string{"ID", "Source", "State", "Entropy", "Published", "Captured",
				"closed_at", "pulse.pulseIndex", "sequence", "Details", "Verify"},
			wantRow: nil,
			wantKeys: []string{"capture_method", "entropy", "entropy_hash", "id", "inserted_at",
				"observation_hash", "source", "source_published_at", "state"},
			wantNet: nil,
		},
	} {
		stdout, _, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "get", tc.id)
		if exit != 0 {
			t.Fatalf("%s: exit=%d\n%s", tc.id, exit, stdout)
		}
		var labels, row []string
		for _, line := range strings.Split(stdout, "\n")[2:] {
			if fields := strings.Fields(line); len(fields) > 0 {
				labels = append(labels, fields[0])
				if fields[0] == "Network" {
					row = fields
				}
			}
		}
		if !slices.Equal(labels, tc.wantLabels) || !slices.Equal(row, tc.wantRow) {
			t.Errorf("%s: card labels %q, network row %q; want %q and %q\n%s", tc.id, labels, row, tc.wantLabels, tc.wantRow, stdout)
		}

		stdout, _, exit = runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "get", tc.id, "--json")
		var got map[string]any
		if exit != 0 || json.Unmarshal([]byte(stdout), &got) != nil {
			t.Fatalf("%s: exit=%d\n%s", tc.id, exit, stdout)
		}
		keys := slices.Sorted(maps.Keys(got))
		if !slices.Equal(keys, tc.wantKeys) || got["network"] != tc.wantNet {
			t.Errorf("%s: --json keys %q, network %v; want %q and %v", tc.id, keys, got["network"], tc.wantKeys, tc.wantNet)
		}
	}
}

func TestCLI_Entropy_Get_ByHash(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, _, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "get", testEntropyStellarHash, "--json")
	if exit != 0 || !strings.Contains(stdout, testEntropyStellarID) {
		t.Fatalf("exit=%d\n%s", exit, stdout)
	}
	if srv.query().Get("filter[entropy_hash]") != testEntropyStellarHash {
		t.Errorf("a hash must become filter[entropy_hash], asked %v", srv.query())
	}
	_, stderr, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "get", testEntropyNISTHash)
	if exit == 0 || !strings.Contains(stderr, "entropy observation not found") {
		t.Errorf("an unknown hash is not found, got exit=%d %q", exit, stderr)
	}
}

func TestCLI_Entropy_Get_BadShapes(t *testing.T) {
	srv := startEntropyServer(t)
	_, stderr, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "get", "nope")
	if exit == 0 || !strings.Contains(stderr, "neither a UUIDv7 id nor a 64-hex-char entropy hash") {
		t.Errorf("exit=%d stderr=%q", exit, stderr)
	}
	_, stderr, exit = runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "get", "019db702-b08c-73dc-a7cd-2c5e011f1dad")
	if exit == 0 || !strings.Contains(stderr, "entropy observation not found") {
		t.Errorf("unknown id: exit=%d stderr=%q", exit, stderr)
	}
	if srv.requests() != 1 {
		t.Errorf("only the well-formed unknown id should reach the server, saw %d requests", srv.requests())
	}
}

func TestCLI_Entropy_MissingAPIKey_NotAuthenticated(t *testing.T) {
	_, stderr, exit := runCLI(t, "--base-url", "http://127.0.0.1:0", "entropy", "latest")
	if exit == 0 || !strings.Contains(stderr, "Not authenticated") {
		t.Errorf("exit=%d stderr=%q", exit, stderr)
	}
}

func TestCLI_Entropy_MutualExclusion_SilentJSON(t *testing.T) {
	_, stderr, exit := runCLI(t, "--api-key", "test-key", "entropy", "latest", "--silent", "--json")
	if exit == 0 || !strings.Contains(stderr, "mutually exclusive") {
		t.Errorf("exit=%d stderr=%q", exit, stderr)
	}
}

// TestCLI_Entropy_List_Backward pins the other direction of R14: --before
// continues from a prev cursor, --max follows prev cursors, rows come
// back in the listing's order (pages fetched backward are prepended), and
// the cursors handed back are the ones that continue from the rows shown.
func TestCLI_Entropy_List_Backward(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, stderr, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key",
		"entropy", "list", "--before", "CURSORB", "--max", "5", "--json")
	if exit != 0 {
		t.Fatalf("exit=%d\n%s", exit, stderr)
	}
	var got struct {
		Observations []struct {
			ID string `json:"id"`
		} `json:"observations"`
		NextCursor string `json:"next_cursor"`
		PrevCursor string `json:"prev_cursor"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout)
	}
	ids := []string{}
	for _, o := range got.Observations {
		ids = append(ids, o.ID)
	}
	if len(ids) != 2 || ids[0] != testEntropyNISTID || ids[1] != testEntropyStellarID {
		t.Errorf("backward pages must be prepended so rows stay in listing order, got %v", ids)
	}
	if got.PrevCursor != "" {
		t.Errorf("the walk reached the start, prev_cursor should be empty, got %q", got.PrevCursor)
	}
	if srv.requests() != 2 || srv.query().Get("page[before]") != "CURSORC" {
		t.Errorf("want two requests, the second continuing from CURSORC; saw %d, last %v", srv.requests(), srv.query())
	}
	// The prev cursor reaching the caller is asserted through --json
	// above; the "Back: --before ..." line it renders is guidance, gated
	// on a terminal, and covered by TestHintBlock_* in-process.
	stdoutBack, stderrBack, _ := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--after", "CURSOR1")
	if strings.Contains(stdoutBack, "Back: --before") || strings.Contains(stderrBack, "Back: --before") {
		t.Errorf("piped output must carry no guidance:\nstdout:\n%s\nstderr:\n%s", stdoutBack, stderrBack)
	}
	_, stderr, exit = runCLI(t, "--base-url", srv.URL, "entropy", "list", "--after", "A", "--before", "B")
	if exit == 0 || !strings.Contains(stderr, "--after and --before are mutually exclusive") {
		t.Errorf("both directions at once must be refused locally: exit=%d %q", exit, stderr)
	}
}

// TestCLI_Entropy_List_OldestFirst pins the sort flip: the walk starts at
// the beginning and the server is asked for ascending order.
func TestCLI_Entropy_List_OldestFirst(t *testing.T) {
	srv := startEntropyServer(t)
	_, _, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--oldest-first", "--json")
	if exit != 0 {
		t.Fatalf("exit=%d", exit)
	}
	if srv.query().Get("sort") != "id" {
		t.Errorf("--oldest-first must ask for ascending order, asked %v", srv.query())
	}
}

// TestCLI_Entropy_List_BadCursor: the server's invalid_keyset is rendered
// as advice about where cursors come from, not as its raw detail.
func TestCLI_Entropy_List_BadCursor(t *testing.T) {
	srv := startEntropyServer(t)
	_, stderr, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--after", "garbage")
	if exit == 0 || !strings.Contains(stderr, "cursor was not recognised") || strings.Contains(stderr, "invalid keyset") {
		t.Errorf("exit=%d stderr=%q", exit, stderr)
	}
}

// TestCLI_Entropy_List_ClampIsAnnounced: a page smaller than the one
// asked for is the server's max_page_size at work; the listing says so
// rather than leaving the caller to count rows.
func TestCLI_Entropy_List_ClampIsAnnounced(t *testing.T) {
	srv := startEntropyServer(t)
	stdout, stderr, exit := runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--limit", "300")
	// The human clamp note is guidance (terminal only, covered in-process
	// by TestHintBlock_*). What a pipeline must see is the --json fact,
	// asserted next, and nothing else.
	if exit != 0 {
		t.Fatalf("exit=%d", exit)
	}
	if strings.Contains(stdout, "the server caps a page") || strings.Contains(stderr, "the server caps a page") {
		t.Errorf("piped output must carry no clamp note:\nstdout:\n%s\nstderr:\n%s", stdout, stderr)
	}
	stdout, _, _ = runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--limit", "300", "--json")
	if !strings.Contains(stdout, `"page_limit": 2`) {
		t.Errorf("--json should carry page_limit when clamped, got:\n%s", stdout)
	}
	stdout, _, _ = runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--limit", "2", "--json")
	if strings.Contains(stdout, "page_limit") {
		t.Errorf("no clamp, no page_limit key, got:\n%s", stdout)
	}
	// A clamped last page has nothing to follow, so the note stays quiet;
	// the JSON still records the fact.
	stdout, _, _ = runCLI(t, "--base-url", srv.URL, "--api-key", "test-key", "entropy", "list", "--limit", "300", "--source", "entropy_nist", "--json")
	if !strings.Contains(stdout, `"page_limit": 2`) {
		t.Errorf("a clamped last page still records page_limit in JSON, got:\n%s", stdout)
	}
}
