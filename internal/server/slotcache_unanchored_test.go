package server

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/process"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
	"github.com/tidwall/gjson"
)

func modelRequest(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	return r.WithContext(shared.SetContext(r.Context(), shared.ReqContextData{Model: "m", ModelID: "m"}))
}

// A raw /v1/completions prompt runs in the chat's slot and overwrites its KV. The
// chat must be saved under its own key BEFORE that happens, and the slot must not
// be credited to the chat afterwards: before the fix, the next switch saved the
// benchmark prompt's KV into the chat's file.
func TestSlotCache_UnanchoredSavesOutgoingAndVacates(t *testing.T) {
	dir := t.TempDir()
	srv := fakeBackend(t, 35000, dir) // the outgoing chat is worth saving
	sc := newEvictTestCache(dir, srv.URL)
	sc.occupant["m"] = &occInfo{key: "chat", dirty: true}

	var savedFirst bool
	h := sc.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := os.Stat(filepath.Join(dir, fileName("m", "chat")))
		savedFirst = err == nil
	}))
	h.ServeHTTP(httptest.NewRecorder(), modelRequest(http.MethodPost, "/v1/completions", `{"prompt":"[0.51 0.13 ..."}`))

	if !savedFirst {
		t.Error("the chat's KV must be saved before the unanchored request overwrites the slot")
	}
	if occ := sc.occupant["m"]; occ != nil {
		t.Fatalf("slot must be left empty after an unanchored request, got %+v", occ)
	}

	// The slot now holds nobody's conversation: an eviction must not save it.
	os.Remove(filepath.Join(dir, fileName("m", "chat")))
	sc.saveOnEvict("m", process.StopTTL)
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("evicting a vacated slot must save nothing, got %d files", len(entries))
	}
}

// Routes that never occupy a slot pass straight through: no save, no claim.
func TestSlotCache_UnanchoredNonSlotRouteUntouched(t *testing.T) {
	dir := t.TempDir()
	srv := fakeBackend(t, 35000, dir)
	sc := newEvictTestCache(dir, srv.URL)
	sc.occupant["m"] = &occInfo{key: "chat", dirty: true}

	h := sc.middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	h.ServeHTTP(httptest.NewRecorder(), modelRequest(http.MethodPost, "/tokenize", `{"content":"hi"}`))

	if occ := sc.occupant["m"]; occ == nil || occ.key != "chat" || !occ.dirty {
		t.Errorf("tokenize must not touch the occupant, got %+v", occ)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("tokenize must not trigger a save, got %d files", len(entries))
	}
}

// On a multi-slot model the unanchored request is pinned to the slot it was
// given, and only that slot is vacated.
func TestSlotCache_UnanchoredMultiSlotPinsAndVacatesOnlyItsSlot(t *testing.T) {
	dir := t.TempDir()
	saved := map[string]int{}
	srv := fakeMultiBackend(t, 2, 0, nil, dir, saved)
	sc := newEvictTestCache(dir, srv.URL)
	sc.slots = func(string) int { return 2 }
	sc.markResident("m", 0, "convA", "", 0)

	var pinned int64 = -1
	h := sc.middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		pinned = gjson.GetBytes(b, "id_slot").Int()
	}))
	h.ServeHTTP(httptest.NewRecorder(), modelRequest(http.MethodPost, "/v1/completions", `{"prompt":"x"}`))

	if pinned != 1 {
		t.Fatalf("expected the unanchored request pinned to the free slot 1, got %d", pinned)
	}
	if occ := sc.occupant[sk("m", 0)]; occ == nil || occ.key != "convA" {
		t.Errorf("slot 0's conversation must be untouched, got %+v", occ)
	}
	if occ := sc.occupant[sk("m", 1)]; occ != nil {
		t.Errorf("slot 1 must be left empty, got %+v", occ)
	}
}

// A snapshot the running process rejects (400: written by a launch with a
// different memory layout) is deleted, so it is not re-read and re-rejected on
// every load. Any other failure keeps it.
func TestSlotCache_RestoreRejectedDropsSnapshot(t *testing.T) {
	for _, tc := range []struct {
		status int
		kept   bool
	}{
		{http.StatusBadRequest, false},
		{http.StatusInternalServerError, true},
	} {
		dir := t.TempDir()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			io.WriteString(w, `{"error":{"message":"Unable to restore slot: No available space in KV cache or invalid slot save file"}}`)
		}))
		sc := newEvictTestCache(dir, srv.URL)
		bin := filepath.Join(dir, fileName("m", "chat"))
		os.WriteFile(bin, []byte("kv"), 0o644)
		sc.writeSavedLen("m", "chat", 100)

		if err := sc.restore(context.Background(), srv.URL, "m", 0, "chat"); err == nil {
			t.Fatalf("status %d: expected a restore error", tc.status)
		}
		_, err := os.Stat(bin)
		if kept := err == nil; kept != tc.kept {
			t.Errorf("status %d: snapshot kept=%v, want %v", tc.status, kept, tc.kept)
		}
		srv.Close()
	}
}
