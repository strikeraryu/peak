package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.2.0", "v0.1.0", true},
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v1.0.0", "v0.9.9", true},
		{"v0.10.0", "v0.9.0", true},
		{"v0.1.0", "dev", true},
		{"dev", "v0.1.0", false},
		{"v0.2.0-rc1", "v0.1.0", true},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func tarball(t *testing.T, name string, body []byte) []byte {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write(body)
	tw.Close()
	zw.Close()
	return buf.Bytes()
}

// A fake GitHub: one release with this machine's archive and checksums.
func fakeGitHub(t *testing.T, archive []byte, sum string) *httptest.Server {
	var srv *httptest.Server
	name := ArchiveName("v9.9.9")
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/"+Repo+"/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(Release{Tag: "v9.9.9", Assets: []Asset{
			{Name: name, URL: srv.URL + "/dl/" + name},
			{Name: "checksums.txt", URL: srv.URL + "/dl/checksums.txt"},
		}})
	})
	mux.HandleFunc("/dl/"+name, func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	mux.HandleFunc("/dl/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", sum, name)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	old := API
	API = srv.URL
	t.Cleanup(func() { API = old })
	return srv
}

func TestInstallReplacesBinary(t *testing.T) {
	archive := tarball(t, "peak", []byte("new peak"))
	h := sha256.Sum256(archive)
	fakeGitHub(t, archive, hex.EncodeToString(h[:]))
	exe := filepath.Join(t.TempDir(), "peak")
	os.WriteFile(exe, []byte("old peak"), 0o755)

	r, err := Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := Install(context.Background(), r, exe); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new peak" {
		t.Fatalf("binary not replaced: %q", b)
	}
	if fi, _ := os.Stat(exe); fi.Mode().Perm()&0o100 == 0 {
		t.Fatal("new binary should be executable")
	}
}

func TestInstallRefusesBadChecksum(t *testing.T) {
	archive := tarball(t, "peak", []byte("tampered"))
	fakeGitHub(t, archive, "0000000000000000000000000000000000000000000000000000000000000000")
	exe := filepath.Join(t.TempDir(), "peak")
	os.WriteFile(exe, []byte("old peak"), 0o755)

	r, _ := Latest(context.Background())
	if err := Install(context.Background(), r, exe); err == nil {
		t.Fatal("a checksum mismatch must not install")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old peak" {
		t.Fatal("the old binary must stay when the update fails")
	}
}
