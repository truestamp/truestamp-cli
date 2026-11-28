// Copyright (c) 2019-2026 Truestamp, Inc.
// SPDX-License-Identifier: Apache-2.0

//go:build smoke

// Live checks of the console's event stream against a running server.
// They are opt-in: the smoke build tag, and both EVENTSURL (the stream's
// URL, such as http://localhost:4010/api/events) and APIKEY set, or every
// test skips. No agent runs them unless the user asks for that run, and
// then only against the server the user names.
//
//	EVENTSURL=http://localhost:4010/api/events APIKEY=truestamp_... \
//	  go test -tags=smoke -run TestSmoke ./internal/sse -v
package sse

import (
	"context"
	"encoding/json/v2"
	"os"
	"testing"
	"time"

	"github.com/truestamp/truestamp-cli/internal/auth"
)

func smokeClient(t *testing.T) *Client {
	t.Helper()
	url, key := os.Getenv("EVENTSURL"), os.Getenv("APIKEY")
	if url == "" || key == "" {
		t.Skip("set EVENTSURL and APIKEY to run the live event stream checks")
	}
	c, err := New(Options{URL: url, Authorizer: auth.APIKeyAuthorizer(key)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

// The stream opens with a welcome naming a catalog, reopens for the whole
// catalog, and stays open past two of the server's 15 s pings without
// the client seeing it end.
func TestSmokeStreamStaysOpen(t *testing.T) {
	c := smokeClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	raw, err := c.Connect(ctx, Subscription{})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	var w struct {
		Streams []struct {
			ID string `json:"id"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(raw, &w); err != nil || len(w.Streams) == 0 {
		t.Fatalf("welcome %s: %v", raw, err)
	}
	if _, err := c.Update(ctx, func(s Subscription) Subscription {
		for _, st := range w.Streams {
			s = s.With(st.ID)
		}
		return s
	}); err != nil {
		t.Fatalf("Update to the catalog: %v", err)
	}
	deadline := time.After(40 * time.Second)
	for {
		select {
		case ev := <-c.Events():
			if ev.Name != StreamEvent {
				t.Fatalf("the stream ended: %s %s %v", ev.Name, ev.Data, ev.Err)
			}
			t.Logf("event %s", ev.ID)
		case <-deadline:
			return
		}
	}
}
