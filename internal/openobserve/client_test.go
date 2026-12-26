package openobserve

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientPush(t *testing.T) {
	var gotPath, gotUser, gotPass string
	var gotRecords []map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUser, gotPass, _ = r.BasicAuth()
		if err := json.NewDecoder(r.Body).Decode(&gotRecords); err != nil {
			t.Errorf("decode body: %v", err)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := &Client{
		BaseURL:    srv.URL,
		Org:        "default",
		User:       "alice@example.com",
		Password:   "secret",
		HTTPClient: srv.Client(),
	}

	err := c.Push(context.Background(), "kids_watch", []map[string]any{
		{"event": "watch", "action": "play_start", "videoId": "dQw4w9WgXcQ"},
	})
	if err != nil {
		t.Fatalf("Push returned error: %v", err)
	}
	if gotPath != "/api/default/kids_watch/_json" {
		t.Errorf("path = %q, want /api/default/kids_watch/_json", gotPath)
	}
	if gotUser != "alice@example.com" || gotPass != "secret" {
		t.Errorf("basic auth = (%q, %q), want (alice@example.com, secret)", gotUser, gotPass)
	}
	if len(gotRecords) != 1 || gotRecords[0]["videoId"] != "dQw4w9WgXcQ" {
		t.Errorf("unexpected records: %+v", gotRecords)
	}
}

func TestClientDisabledIsNoop(t *testing.T) {
	c := &Client{BaseURL: "http://127.0.0.1:1"}
	if c.Enabled() {
		t.Fatal("expected client without credentials to be disabled")
	}
	if err := c.Push(context.Background(), "kids_watch", []map[string]any{{"a": 1}}); err != nil {
		t.Fatalf("disabled Push should be a no-op, got: %v", err)
	}
}
