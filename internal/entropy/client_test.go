// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

package entropy

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/truestamp/truestamp-cli/internal/auth"
	"github.com/truestamp/truestamp-cli/internal/httpclient"
)

func init() {
	httpclient.Init(0)
	auth.SetDefault(auth.Resolve(auth.Credentials{APIKey: "test-key", APIKeyExplicit: true}, auth.Store{}))
}

const (
	validID   = "01a07335-b8fe-7ef2-856c-c9b4eca99850"
	validHash = "4142459a2859a57a5e5d6540579b977215d6329110adc0a890fdce6f05054f2d"
)

func serve(t *testing.T, body string) (Config, *url.URL) {
	t.Helper()
	var last url.URL
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		last = *r.URL
		w.Header().Set("Content-Type", "application/vnd.api+json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return Config{APIURL: srv.URL}, &last
}

// observationHash is an observation_hash for the fixtures.
const observationHash = "812c6486dd17951b3cc4e091530a685b98488b1ffdddab08c867b84d5bc2172d"

// observationJSON is an entropy observation as the server's JSON:API
// serves it: a resource object whose attributes are exactly the public
// attributes of Truestamp.Entropy.EntropyObservation (in
// lib/truestamp/entropy/entropy_observation.ex of truestamp-v2): no
// signature, signing_key_id, metadata or metadata_hash
// (test/truestamp_web/record_fields_surfaces_test.exs there), and the
// network the source was read from.
func observationJSON(id, source string) string {
	return `{"type":"entropy_observation","id":"` + id + `","attributes":{"source":"` + source + `",
	  "network":"public","state":"committed","entropy_hash":"` + validHash + `","observation_hash":"` + observationHash + `",
	  "capture_method":"http_sse","source_published_at":"2026-09-05T20:29:07.000000Z","inserted_at":"2026-09-05T20:29:07.848738Z",
	  "block_id":"01a07335-b000-7000-8000-000000000001",
	  "entropy":{"closed_at":"2026-09-05T20:29:07Z","hash":"abc","paging_token":"19427477109604352","sequence":4523312}},
	  "relationships":{"block":{"links":{},"meta":{}}},
	  "links":{"self":"http://localhost/api/json/entropy_observations/` + id + `"},"meta":{}}`
}

// The client decodes every attribute the server serves into the field of
// its name, and carries no field the server does not send: re-encoded,
// an observation has exactly the server's attribute names and its id.
// Mutants killed: a field for signing_key_id, signature, metadata or
// metadata_hash put back without omitempty (the re-encoding gains a
// key); the network field dropped or under another name (the decoded
// value or the key set differs).
func TestGet_DecodesTheServersObservation(t *testing.T) {
	cfg, _ := serve(t, `{"data":`+observationJSON(validID, "entropy_stellar")+`}`)
	o, err := Get(context.Background(), cfg, validID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	want := Observation{
		ID: validID, Source: "entropy_stellar", Network: "public", State: "committed",
		EntropyHash: validHash, ObservationHash: observationHash, CaptureMethod: "http_sse",
		SourcePublishedAt: "2026-09-05T20:29:07.000000Z", InsertedAt: "2026-09-05T20:29:07.848738Z",
		BlockID: "01a07335-b000-7000-8000-000000000001",
		Entropy: map[string]any{"closed_at": "2026-09-05T20:29:07Z", "hash": "abc",
			"paging_token": "19427477109604352", "sequence": jsontext.Value("4523312")},
	}
	if !reflect.DeepEqual(*o, want) {
		t.Errorf("decoded\n%+v\nwant\n%+v", *o, want)
	}
	encoded, err := json.Marshal(o, json.Deterministic(true))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]jsontext.Value
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	keys := slices.Sorted(maps.Keys(fields))
	wantKeys := []string{"block_id", "capture_method", "entropy", "entropy_hash", "id", "inserted_at", "network",
		"observation_hash", "source", "source_published_at", "state"}
	if !slices.Equal(keys, wantKeys) {
		t.Errorf("re-encoded keys %q; want %q", keys, wantKeys)
	}
}

// Observation has a field for exactly the server's public attributes,
// whatever each tag's options: a field the server does not send is
// caught even where omitempty keeps it out of every re-encoding of a
// server answer. Mutants killed: a Signature field tagged
// "signature,omitempty" added; a SigningKeyID field tagged
// "signing_key_id,omitempty" added (with or without a card row for it).
func TestObservation_HasAFieldForEachPublicAttributeOnly(t *testing.T) {
	typ := reflect.TypeOf(Observation{})
	var names []string
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		names = append(names, name)
	}
	slices.Sort(names)
	want := []string{"block_id", "capture_method", "entropy", "entropy_hash", "id", "inserted_at", "network",
		"observation_hash", "source", "source_published_at", "state"}
	if !slices.Equal(names, want) {
		t.Errorf("Observation's JSON names %q; want %q", names, want)
	}
}

// TestGet_DecodesNumbersExactly pins the decode of jsonnumber.AsWritten: a ledger
// sequence must survive as the digits the source published, never as a
// float64 that re-prints in scientific notation.
func TestGet_DecodesNumbersExactly(t *testing.T) {
	cfg, _ := serve(t, `{"data":`+observationJSON(validID, "entropy_stellar")+`}`)
	o, err := Get(context.Background(), cfg, validID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if o.ID != validID || o.Source != "entropy_stellar" || o.BlockID != "01a07335-b000-7000-8000-000000000001" {
		t.Errorf("decoded %+v", o)
	}
	seq, ok := o.Entropy["sequence"].(jsontext.Value)
	if !ok || string(seq) != "4523312" {
		t.Errorf("sequence should decode as the jsontext.Value 4523312, got %T %v", o.Entropy["sequence"], o.Entropy["sequence"])
	}
}

func TestList_QueryShape(t *testing.T) {
	cfg, last := serve(t, `{"data":[`+observationJSON(validID, "entropy_nist")+`]}`)
	page, err := List(context.Background(), cfg, ListOptions{Source: "entropy_nist", Limit: 7})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(page.Observations) != 1 {
		t.Fatalf("want 1 row, got %d", len(page.Observations))
	}
	q := last.Query()
	if q.Get("sort") != "-id" || q.Get("page[limit]") != "7" || q.Get("filter[source]") != "entropy_nist" {
		t.Errorf("query = %v", q)
	}
	if _, err := List(context.Background(), cfg, ListOptions{Source: "nist", Limit: 1}); err == nil {
		t.Error("a bare source name must be refused; the wire names are the vocabulary")
	}
}

func TestByHash_FiltersAndDetectsAmbiguity(t *testing.T) {
	cfg, last := serve(t, `{"data":[`+observationJSON(validID, "entropy_stellar")+`]}`)
	o, err := ByHash(context.Background(), cfg, validHash)
	if err != nil || o.ID != validID {
		t.Fatalf("ByHash: %v %v", o, err)
	}
	if last.Query().Get("filter[entropy_hash]") != validHash || last.Query().Get("page[limit]") != "2" {
		t.Errorf("query = %v", last.Query())
	}
	cfg, _ = serve(t, `{"data":[`+observationJSON(validID, "entropy_stellar")+`,`+observationJSON(validID, "entropy_nist")+`]}`)
	if _, err := ByHash(context.Background(), cfg, validHash); !errors.Is(err, ErrAmbiguousHash) {
		t.Errorf("two matches must be ErrAmbiguousHash, got %v", err)
	}
	cfg, _ = serve(t, `{"data":[]}`)
	if _, err := ByHash(context.Background(), cfg, validHash); !errors.Is(err, ErrNotFound) {
		t.Errorf("no match must be ErrNotFound, got %v", err)
	}
	if _, err := ByHash(context.Background(), cfg, "ZZ"); err == nil {
		t.Error("a malformed hash must be refused before any request")
	}
}

func TestLatest_EmptyIsNotFound(t *testing.T) {
	cfg, last := serve(t, `{"data":[]}`)
	if _, err := Latest(context.Background(), cfg, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
	if last.Query().Get("page[limit]") != "1" || last.Query().Has("filter[source]") {
		t.Errorf("latest across sources must ask for one row with no source filter, got %v", last.Query())
	}
}

// TestValidateSource pins the closed set to the sources the server's
// entropy_observation resource serves (its source attribute's one_of, in
// lib/truestamp/entropy/entropy_observation.ex of truestamp-v2), in the
// CLI's order. Mutant killed: a source dropped from or added to Sources.
func TestValidateSource(t *testing.T) {
	if want := []string{"entropy_nist", "entropy_stellar", "entropy_bitcoin", "entropy_drand"}; !slices.Equal(Sources, want) {
		t.Errorf("Sources = %q, want %q", Sources, want)
	}
	for _, s := range Sources {
		if err := ValidateSource(s); err != nil {
			t.Errorf("%s rejected: %v", s, err)
		}
	}
	for _, bad := range []string{"", "nist", "stellar", "drand", "ENTROPY_NIST", "ENTROPY_DRAND", "entropy"} {
		if err := ValidateSource(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
