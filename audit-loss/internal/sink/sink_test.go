package sink

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"audit-loss/internal/otlpjson"
)

func TestIngestDuplicateAndStats(t *testing.T) {
	dir := t.TempDir()
	start := time.Date(2026, 11, 4, 12, 0, 0, 0, time.UTC)
	finish := start.Add(time.Second)
	spammer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"run_id":      "run1",
			"sent":        2,
			"rejected":    0,
			"started_at":  start.Format(time.RFC3339Nano),
			"finished_at": finish.Format(time.RFC3339Nano),
		})
	}))
	defer spammer.Close()

	store := New(dir, spammer.URL, time.Second)
	now := finish.Add(2 * time.Second)
	store.now = func() time.Time { return now }

	body := mustLogs(t, "run1", "1", "main")
	post(t, store, "/v1/logs", body)
	post(t, store, "/v1/logs", body)
	now = now.Add(2 * time.Second)

	rec := httptest.NewRequest(http.MethodGet, "/stats?run_id=run1", nil)
	rr := httptest.NewRecorder()
	store.Handler().ServeHTTP(rr, rec)
	var stats Stats
	if err := json.Unmarshal(rr.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.Received != 1 || stats.Duplicates != 1 || stats.ByCollector["main"] != 1 {
		t.Fatalf("stats %+v", stats)
	}
	if stats.Status != "drained" {
		t.Fatalf("status %s", stats.Status)
	}
	if len(stats.Missing) != 1 || stats.Missing[0] != 2 {
		t.Fatalf("missing %+v", stats.Missing)
	}
	if _, err := os.Stat(filepath.Join(dir, "run1", "summary.json")); err != nil {
		t.Fatal(err)
	}
}

func TestRunningDoesNotCallGapsLoss(t *testing.T) {
	dir := t.TempDir()
	store := New(dir, "", time.Second)
	store.now = time.Now
	post(t, store, "/v1/logs", mustLogs(t, "run2", "1", "secondary"))
	req := httptest.NewRequest(http.MethodGet, "/stats?run_id=run2", nil)
	rr := httptest.NewRecorder()
	store.Handler().ServeHTTP(rr, req)
	var stats Stats
	if err := json.Unmarshal(rr.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.Status != "running" || len(stats.Missing) != 0 {
		t.Fatalf("stats %+v", stats)
	}
}

func TestPercentile(t *testing.T) {
	got := latencyStats([]float64{1, 2, 3, 4, 10})
	if got.Min != 1 || got.Max != 10 || got.P50 != 3 || got.P95 != 10 || got.Avg != 4 {
		t.Fatalf("%+v", got)
	}
}

func TestInvalidRunIDs(t *testing.T) {
	ids := []string{"", ".", "..", "../outside", "run/../../outside", "/tmp/outside", `..\outside`, `C:\outside`, "run.id", "run id", "rún", "run\x00id", strings.Repeat("a", 129)}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			for _, endpoint := range []string{"/stats", "/rejected", "/v1/logs"} {
				t.Run(endpoint, func(t *testing.T) {
					dir := t.TempDir()
					store := New(dir, "", time.Second)
					var req *http.Request
					switch endpoint {
					case "/stats":
						req = httptest.NewRequest(http.MethodGet, endpoint+"?run_id="+url.QueryEscape(id), nil)
					case "/rejected":
						raw, err := json.Marshal(map[string]any{"run_id": id, "sequence": 1})
						if err != nil {
							t.Fatal(err)
						}
						req = httptest.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
					case "/v1/logs":
						req = httptest.NewRequest(http.MethodPost, endpoint, bytes.NewReader(mustLogs(t, id, "1", "main")))
					}
					rr := httptest.NewRecorder()
					store.Handler().ServeHTTP(rr, req)
					if rr.Code != http.StatusBadRequest {
						t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
					}
					entries, err := os.ReadDir(dir)
					if err != nil {
						t.Fatal(err)
					}
					if len(entries) != 0 || len(store.runs) != 0 {
						t.Fatal("invalid ID changed files or run state")
					}
				})
			}
			store := New(t.TempDir(), "", time.Second)
			if root, err := store.openRun(id, true); err == nil {
				_ = root.Close()
				t.Fatal("filesystem boundary accepted invalid ID")
			}
		})
	}
}

func TestInvalidRunIDRejectsEntireBatch(t *testing.T) {
	store := New(t.TempDir(), "", time.Second)
	raw, err := otlpjson.Build([]otlpjson.Record{
		{Sequence: "1", RunID: "safe", Body: "valid"},
		{Sequence: "2", RunID: "../outside", Body: "invalid"},
	})
	if err != nil {
		t.Fatal(err)
	}
	rr := httptest.NewRecorder()
	store.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader(raw)))
	if rr.Code != http.StatusBadRequest || len(store.runs) != 0 {
		t.Fatalf("status %d, runs %d", rr.Code, len(store.runs))
	}
	if _, err := os.Stat(filepath.Join(store.Dir, "safe")); !os.IsNotExist(err) {
		t.Fatalf("batch was partially saved: %v", err)
	}
}

func TestValidRunIDsAndReload(t *testing.T) {
	for _, id := range []string{"run1", "Run_2026-12-02", strings.Repeat("a", 128)} {
		t.Run(id, func(t *testing.T) {
			dir := t.TempDir()
			store := New(dir, "", time.Second)
			body := mustLogs(t, id, "1", "main")
			post(t, store, "/v1/logs", body)
			post(t, store, "/v1/logs", body)
			raw, err := json.Marshal(map[string]any{"run_id": id, "sequence": 2})
			if err != nil {
				t.Fatal(err)
			}
			post(t, store, "/rejected", raw)
			// A fresh store must load records and metadata through rooted reads.
			store = New(dir, "", time.Second)
			rr := httptest.NewRecorder()
			store.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/stats?run_id="+id, nil))
			var stats Stats
			if err := json.Unmarshal(rr.Body.Bytes(), &stats); err != nil {
				t.Fatal(err)
			}
			if rr.Code != http.StatusOK || stats.Received != 1 || stats.Duplicates != 1 || stats.VerifyFailures != 1 {
				t.Fatalf("status %d, stats %+v", rr.Code, stats)
			}
		})
	}
}

func TestSymlinksCannotEscapeStore(t *testing.T) {
	for _, target := range []string{"run", "1.txt", "meta.json", "summary.json"} {
		t.Run(target, func(t *testing.T) {
			base := t.TempDir()
			dir := filepath.Join(base, "sink")
			outside := filepath.Join(base, "outside")
			for _, path := range []string{dir, outside, filepath.Join(dir, "safe")} {
				if err := os.MkdirAll(path, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			original := map[string]string{
				"1.txt":        "collector=outside\nlatency_ms=42\n",
				"meta.json":    `{"duplicates":99,"verify_failures":99}`,
				"summary.json": "outside summary",
			}
			for name, text := range original {
				if err := os.WriteFile(filepath.Join(outside, name), []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			link := filepath.Join(dir, "safe", target)
			destination := filepath.Join("..", "..", "outside", target)
			if target == "run" {
				// Use a separate ID because safe already exists.
				link = filepath.Join(dir, "linked")
				destination = filepath.Join("..", "outside")
			}
			if err := os.Symlink(destination, link); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			id := "safe"
			if target == "run" {
				id = "linked"
			}
			store := New(dir, "", time.Second)
			st := &runState{collectors: map[int]string{}, latency: map[int]float64{}}
			store.load(id, st)
			if len(st.collectors) != 0 || st.duplicates != 0 || st.verifyFail != 0 {
				t.Fatalf("loaded data outside store: %+v", st)
			}
			store.save(id, 1, "main", 0, "test")
			err := store.writeMeta(id, st)
			if (target == "run" || target == "meta.json") && err == nil {
				t.Fatal("metadata write followed escaping symlink")
			}
			rr := httptest.NewRecorder()
			store.Handler().ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/stats?run_id="+id, nil))
			if (target == "run" || target == "summary.json") && rr.Code != http.StatusInternalServerError {
				t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
			}
			for name, text := range original {
				got, err := os.ReadFile(filepath.Join(outside, name))
				if err != nil || string(got) != text {
					t.Fatalf("outside file %s changed: %q, %v", name, got, err)
				}
			}
		})
	}
}

func post(t *testing.T, store *Store, path string, body []byte) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	rr := httptest.NewRecorder()
	store.Handler().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("%s %d %s", path, rr.Code, rr.Body.String())
	}
}

func mustLogs(t *testing.T, runID, seq, collector string) []byte {
	t.Helper()
	raw, err := otlpjson.Build([]otlpjson.Record{{
		Sequence: seq,
		Scenario: "happy",
		RunID:    runID,
		Emit:     "100",
		Body:     "audit log",
		Attrs:    map[string]string{"demo.collector": collector},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
