package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"strings"
	"testing"
)

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// bomb is a tiny archive whose one entry unpacks to size bytes of zeros.
func bomb(t *testing.T, name string, size int64) []byte {
	var buf bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: size, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(tw, zeros{}, size); err != nil {
		t.Fatal(err)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// An entry larger than the space left on the disk is refused before a
// byte of it is written; a configuration or key file has a small cap of
// its own whatever the disk.
func TestRestoreRefusesWhatDoesNotFit(t *testing.T) {
	old := freeSpace
	defer func() { freeSpace = old }()
	freeSpace = func(string) (uint64, bool) { return 64 << 20, true }
	dir := t.TempDir()
	_, err := Restore(bytes.NewReader(bomb(t, "history.db", 200<<20)), dir, dir+"/monitors.conf", "", true)
	if err == nil || !strings.Contains(err.Error(), "space") {
		t.Fatalf("200 MB into 64 MB free: %v", err)
	}
	if fi, err := os.Stat(dir + "/history.db.restore"); err == nil && fi.Size() > 0 {
		t.Fatalf("%d bytes written before refusing", fi.Size())
	}
	freeSpace = func(string) (uint64, bool) { return 1 << 40, true }
	_, err = Restore(bytes.NewReader(bomb(t, "monitors.conf", 100<<20)), dir, dir+"/monitors.conf", "", true)
	if err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("100 MB configuration: %v", err)
	}
}
