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
	table, err := downloadASTable(t.Context(), srv.Client(), srv.URL, path)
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

	table, err := downloadASTable(t.Context(), srv.Client(), srv.URL, path)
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
			if _, err := downloadASTable(t.Context(), srv.Client(), srv.URL, path); err == nil {
				t.Error("got no error, want one")
			}
			checkOnlyFile(t, path, zipped(t, oldLines))

			// Without an old table, a bad one must not be saved either.
			dir := t.TempDir()
			if _, err := downloadASTable(t.Context(), srv.Client(), srv.URL, filepath.Join(dir, "table.gz")); err == nil {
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
	if _, err := downloadASTable(t.Context(), srv.Client(), srv.URL, path); err == nil {
		t.Error("got no error, but the table was not saved")
	}
}

func TestDownloadASTableStatusInError(t *testing.T) {
	srv := serve(t, http.StatusServiceUnavailable, nil)
	_, err := downloadASTable(t.Context(), srv.Client(), srv.URL, saveOld(t))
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
	_, err := downloadASTable(ctx, srv.Client(), srv.URL, path)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got error %v, want it to wrap %v", err, context.DeadlineExceeded)
	}
	checkOnlyFile(t, path, zipped(t, oldLines))
}
