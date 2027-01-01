package route

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// ASTableURL is the IPv4 table from iptoasn.com, zipped with gzip. It is public
// domain and takes about 9 MB.
const ASTableURL = "https://iptoasn.com/data/ip2asn-v4.tsv.gz"

// maxASTableAge is how long we use a saved table before asking for a newer one.
// Addresses rarely move from one network to another.
const maxASTableAge = 30 * 24 * time.Hour

// errNotModified means that the server has no newer table than ours.
var errNotModified = errors.New("AS table has not changed")

// readASTable reads a table that downloadASTable saved at path. When there is no
// such file, the error wraps fs.ErrNotExist.
func readASTable(path string) (*ASTable, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open AS table: %w", err)
	}
	defer f.Close()

	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, fmt.Errorf("unzip AS table: %w", err)
	}

	return ParseASTable(z)
}

// downloadASTable downloads the table from url, saves it at path and returns it.
// The file stays zipped, exactly as the server sent it. The folder is created if
// it does not exist.
//
// A new table replaces the old one only after readASTable accepts it. On any error
// the old file stays as it was. No temporary files are left behind.
//
// If since is not zero, the server sends the table only if it changed after that
// moment. Otherwise it answers with status 304 and we return errNotModified.
func downloadASTable(ctx context.Context, client *http.Client, url, path string, since time.Time) (*ASTable, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create new request: %w", err)
	}

	if !since.IsZero() {
		req.Header.Set("If-Modified-Since", since.UTC().Format(http.TimeFormat))
	}

	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send http request: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode == http.StatusNotModified {
		return nil, errNotModified
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("table download request: %s", response.Status)
	}

	dir := filepath.Dir(path)
	err = os.MkdirAll(dir, 0o755)
	if err != nil {
		return nil, fmt.Errorf("create folder: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "asn-*.tmp")
	if err != nil {
		return nil, fmt.Errorf("create temp file: %w", err)
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()

	_, err = io.Copy(tmp, response.Body)
	if err != nil {
		return nil, fmt.Errorf("copying http response body: %w", err)
	}
	if err = tmp.Close(); err != nil {
		return nil, fmt.Errorf("close temp file: %w", err)
	}

	table, err := readASTable(tmp.Name())
	if err != nil {
		return nil, err
	}

	err = os.Rename(tmp.Name(), path)
	if err != nil {
		return nil, fmt.Errorf("rename temp file: %w", err)
	}
	return table, nil
}

// LoadASTable returns the table saved at path, or downloads it from url.
//
//   - A good table newer than maxASTableAge is used without asking the server.
//   - For an older one, we ask the server if it has something newer. If it does not,
//     the file gets the current date, so we ask again only after maxASTableAge.
//   - If we cannot get a newer one, we return the old one without an error. The file
//     keeps its date, so the next run tries again.
//   - A missing or broken file is always downloaded again, whatever its date is.
//
// It fails only when there is no good table on disk and the download fails too.
func LoadASTable(ctx context.Context, client *http.Client, url, path string) (*ASTable, error) {
	table, err := readASTable(path)
	if err != nil {
		return downloadASTable(ctx, client, url, path, time.Time{})
	}

	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("get AS table file info: %w", err)
	}
	dateModified := info.ModTime()

	if time.Since(dateModified) < maxASTableAge {
		return table, nil
	}

	newTable, err := downloadASTable(ctx, client, url, path, dateModified) // table out of date, needs to be re-downloaded
	if errors.Is(err, errNotModified) {
		_ = os.Chtimes(path, time.Now(), time.Now()) // no changes in table, just resetting the 30-day counter
		return table, nil
	}
	if err != nil {
		return table, nil
	}

	return newTable, nil
}
