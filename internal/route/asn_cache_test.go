package route

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// These tests also catch files that are never closed: Windows refuses to delete an
// open file, so the cleanup of t.TempDir fails.

const (
	oldLines = "8.8.8.0\t8.8.8.255\t15169\tUS\tOLD\n"
	newLines = "8.8.8.0\t8.8.8.255\t15169\tUS\tNEW\n"
)

func zipped(t *testing.T, text string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// serve starts a fake server that always gives the same answer.
func serve(t *testing.T, status int, body []byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// saveOld puts an old table in a new folder and returns its path.
func saveOld(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "table.gz")
	if err := os.WriteFile(path, zipped(t, oldLines), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// checkOnlyFile checks that path holds these bytes and that its folder has nothing else.
func checkOnlyFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the saved file has %d bytes and is not the expected one, which has %d", len(got), len(want))
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name() != filepath.Base(path) {
			t.Errorf("%s was left behind", entry.Name())
		}
	}
}

// checkName checks which version of the table we got.
func checkName(t *testing.T, table *ASTable, want string) {
	t.Helper()
	if table == nil {
		t.Fatal("got no table and no error")
	}
	if got, _ := table.Lookup(netip.MustParseAddr("8.8.8.8")); got.Name != want {
		t.Errorf("8.8.8.8 belongs to %q, want %q", got.Name, want)
	}
}

func TestReadASTable(t *testing.T) {
	table, err := readASTable(saveOld(t))
	if err != nil {
		t.Fatal(err)
	}
	checkName(t, table, "OLD")
}

func TestReadASTableMissing(t *testing.T) {
	// This is how we recognize the first run.
	_, err := readASTable(filepath.Join(t.TempDir(), "table.gz"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("got error %v, want it to wrap %v", err, fs.ErrNotExist)
	}
}

func TestDownloadASTableFirstRun(t *testing.T) {
	body := zipped(t, newLines)
	srv := serve(t, http.StatusOK, body)

	// On the first run our folder does not exist yet.
	path := filepath.Join(t.TempDir(), "PingOracle", "table.gz")
	table, err := downloadASTable(t.Context(), srv.Client(), srv.URL, path, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	checkName(t, table, "NEW")
	checkOnlyFile(t, path, body)

	saved, err := readASTable(path)
	if err != nil {
		t.Fatalf("the saved table cannot be read back: %v", err)
	}
	checkName(t, saved, "NEW")
}

func TestDownloadASTableReplacesOld(t *testing.T) {
	path := saveOld(t)
	body := zipped(t, newLines)
	srv := serve(t, http.StatusOK, body)

	table, err := downloadASTable(t.Context(), srv.Client(), srv.URL, path, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	checkName(t, table, "NEW")
	checkOnlyFile(t, path, body)
}

func TestDownloadASTableRejectsBadAnswers(t *testing.T) {
	good := zipped(t, newLines)
	badChecksum := bytes.Clone(good)
	badChecksum[len(badChecksum)-8] ^= 0xff // gzip ends with a checksum and a length, 4 bytes each

	tests := []struct {
		name   string
		status int
		body   []byte
	}{
		// The body is good on purpose: only the status says that something is wrong.
		{"server error", http.StatusServiceUnavailable, good},
		{"web page instead of the table", http.StatusOK, []byte("<html>Please log in to the hotel Wi-Fi</html>")},
		{"not zipped", http.StatusOK, []byte(newLines)},
		{"half of the file", http.StatusOK, good[:len(good)/2]},
		{"bad checksum", http.StatusOK, badChecksum},
		{"empty answer", http.StatusOK, nil},
		{"empty table", http.StatusOK, zipped(t, "")},
		{"broken table", http.StatusOK, zipped(t, newLines+"broken\n")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := serve(t, tt.status, tt.body)

			path := saveOld(t)
			if _, err := downloadASTable(t.Context(), srv.Client(), srv.URL, path, time.Time{}); err == nil {
				t.Error("got no error, want one")
			}
			checkOnlyFile(t, path, zipped(t, oldLines))

			// Without an old table, a bad one must not be saved either.
			dir := t.TempDir()
			if _, err := downloadASTable(t.Context(), srv.Client(), srv.URL, filepath.Join(dir, "table.gz"), time.Time{}); err == nil {
				t.Error("first run: got no error, want one")
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Errorf("first run: %s was left behind", entries[0].Name())
			}
		})
	}
}

func TestDownloadASTableCannotReplace(t *testing.T) {
	// A folder sits where the table should go, so the new table cannot be put there.
	path := filepath.Join(t.TempDir(), "table.gz")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	srv := serve(t, http.StatusOK, zipped(t, newLines))
	if _, err := downloadASTable(t.Context(), srv.Client(), srv.URL, path, time.Time{}); err == nil {
		t.Error("got no error, but the table was not saved")
	}
}

func TestDownloadASTableStatusInError(t *testing.T) {
	srv := serve(t, http.StatusServiceUnavailable, nil)
	_, err := downloadASTable(t.Context(), srv.Client(), srv.URL, saveOld(t), time.Time{})
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("error %v should mention the status code 503", err)
	}
}

func TestDownloadASTableStopsHalfway(t *testing.T) {
	// The server sends half of the file and then goes silent, like a bad connection.
	// The deadline must end the wait. If ctx is ignored, the server hangs up after 3
	// seconds, so the test fails instead of waiting forever.
	body := zipped(t, newLines)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Write(body[:len(body)/2])
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()

	path := saveOld(t)
	_, err := downloadASTable(ctx, srv.Client(), srv.URL, path, time.Time{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got error %v, want it to wrap %v", err, context.DeadlineExceeded)
	}
	checkOnlyFile(t, path, zipped(t, oldLines))
}

// fakeSite behaves like iptoasn.com: it sends the table only if it changed since the
// date in the request, and answers 304 if it did not.
type fakeSite struct {
	*httptest.Server
	requests atomic.Int32
	down     atomic.Bool // answer 503 to everything
}

func startSite(t *testing.T, modified time.Time, body []byte) *fakeSite {
	t.Helper()
	site := &fakeSite{}
	site.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		site.requests.Add(1)
		if site.down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		http.ServeContent(w, r, "", modified, bytes.NewReader(body))
	}))
	t.Cleanup(site.Close)
	return site
}

func TestDownloadASTableSince(t *testing.T) {
	modified := time.Date(2026, 12, 23, 19, 25, 39, 0, time.UTC)
	body := zipped(t, newLines)

	// HTTP dates are always in UTC, but the date of a file is in local time. In both
	// cases below, sending the local hour as if it were UTC gives the wrong answer.
	tests := []struct {
		name    string
		since   time.Time
		changed bool
	}{
		{"same moment, in New York", modified.In(time.FixedZone("EST", -5*3600)), false},
		{"one hour before, in Bucharest", modified.Add(-time.Hour).In(time.FixedZone("EET", 2*3600)), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			site := startSite(t, modified, body)
			path := saveOld(t)
			table, err := downloadASTable(t.Context(), site.Client(), site.URL, path, tt.since)
			if !tt.changed {
				if !errors.Is(err, errNotModified) {
					t.Errorf("got error %v, want %v", err, errNotModified)
				}
				checkOnlyFile(t, path, zipped(t, oldLines))
				return
			}
			if err != nil {
				t.Fatalf("got error %v, want the new table", err)
			}
			checkName(t, table, "NEW")
			checkOnlyFile(t, path, body)
		})
	}
}

func TestLoadASTable(t *testing.T) {
	const (
		fresh = maxASTableAge - time.Hour
		stale = maxASTableAge + time.Hour

		// When the site changed its table: before or after we saved ours.
		before = stale + 24*time.Hour
		after  = time.Hour
	)
	oldTable, newTable := zipped(t, oldLines), zipped(t, newLines)
	broken := oldTable[:len(oldTable)/2]

	tests := []struct {
		name     string
		saved    []byte // nil means that there is no file yet
		age      time.Duration
		changed  time.Duration // how long ago the site changed its table
		down     bool
		want     string // which table we get, or "" for an error
		requests int32
		newDate  bool // the file must have the current date afterwards
	}{
		{"first run", nil, 0, after, false, "NEW", 1, true},
		{"first run and the site is down", nil, 0, after, true, "", 1, false},
		{"fresh", oldTable, fresh, after, false, "OLD", 0, false},
		{"stale and the site has a new one", oldTable, stale, after, false, "NEW", 1, true},
		{"stale and nothing changed", oldTable, stale, before, false, "OLD", 1, true},
		{"stale and the site is down", oldTable, stale, after, true, "OLD", 1, false},

		// Asking "did it change?" would get a 304 here, and we would keep a broken file.
		{"fresh but broken", broken, fresh, before, false, "NEW", 1, true},
		{"stale and broken", broken, stale, before, false, "NEW", 1, true},
		{"broken and the site is down", broken, fresh, before, true, "", 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now := time.Now().Truncate(time.Second)
			site := startSite(t, now.Add(-tt.changed), newTable)
			site.down.Store(tt.down)

			path := filepath.Join(t.TempDir(), "table.gz")
			savedAt := now.Add(-tt.age)
			if tt.saved != nil {
				if err := os.WriteFile(path, tt.saved, 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(path, savedAt, savedAt); err != nil {
					t.Fatal(err)
				}
			}

			table, err := LoadASTable(t.Context(), site.Client(), site.URL, path)
			if got := site.requests.Load(); got != tt.requests {
				t.Errorf("the site got %d requests, want %d", got, tt.requests)
			}
			if tt.want == "" {
				if err == nil {
					t.Error("got no error, want one")
				}
				return
			}
			if err != nil {
				t.Fatalf("got error %v, want the %s table", err, tt.want)
			}
			checkName(t, table, tt.want)
			if tt.want == "NEW" {
				checkOnlyFile(t, path, newTable)
			} else {
				checkOnlyFile(t, path, oldTable)
			}

			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if age := time.Since(info.ModTime()); tt.newDate && age > time.Minute {
				t.Errorf("the file is dated %v ago, want the current date", age.Round(time.Minute))
			}
			if !tt.newDate && !info.ModTime().Equal(savedAt) {
				t.Errorf("the date of the file changed from %v to %v", savedAt, info.ModTime())
			}
		})
	}
}

func TestLoadASTableSilentSite(t *testing.T) {
	// The site accepts the connection and never answers. The old table is still good.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	defer srv.Close()
	client := srv.Client()
	client.Timeout = 200 * time.Millisecond

	path := saveOld(t)
	savedAt := time.Now().Add(-maxASTableAge - time.Hour)
	if err := os.Chtimes(path, savedAt, savedAt); err != nil {
		t.Fatal(err)
	}
	table, err := LoadASTable(t.Context(), client, srv.URL, path)
	if err != nil {
		t.Fatalf("got error %v, want the old table", err)
	}
	checkName(t, table, "OLD")
}
