package route

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
)

// ASTableURL is the IPv4 table from iptoasn.com, zipped with gzip. It is public
// domain and takes about 9 MB.
const ASTableURL = "https://iptoasn.com/data/ip2asn-v4.tsv.gz"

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
func downloadASTable(ctx context.Context, client *http.Client, url, path string) (*ASTable, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("create new request: %w", err)
	}

	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("send http request: %w", err)
	}
	defer response.Body.Close()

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
