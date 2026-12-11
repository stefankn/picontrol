package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name string
	body string
	typ  byte
}

func tarball(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: 0o755, Size: int64(len(e.body))}
		switch e.typ {
		case tar.TypeDir:
			hdr.Size = 0
		case tar.TypeSymlink:
			hdr.Size, hdr.Linkname = 0, e.body
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if hdr.Size > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sumLine(data []byte, name string) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:]) + "  " + name + "\n"
}

// fakeGitHub serves one release, v1.2.3, with the given tarball and sums.
func fakeGitHub(t *testing.T, tgz []byte, sums string) *Client {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	release := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			http.Error(w, "no user agent", http.StatusForbidden)
			return
		}
		json.NewEncoder(w).Encode(Release{
			Tag: "v1.2.3",
			URL: srv.URL + "/notes",
			Assets: []Asset{
				{Name: AssetName("v1.2.3"), URL: srv.URL + "/dl/tarball"},
				{Name: SumsName, URL: srv.URL + "/dl/sums"},
			},
		})
	}
	mux.HandleFunc("GET /releases/latest", release)
	mux.HandleFunc("GET /releases/tags/v1.2.3", release)
	mux.HandleFunc("GET /dl/tarball", func(w http.ResponseWriter, r *http.Request) { w.Write(tgz) })
	mux.HandleFunc("GET /dl/sums", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(sums)) })
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Client{API: srv.URL, HTTP: srv.Client(), UserAgent: "picontrol/test"}
}

func goodRelease(t *testing.T) []byte {
	return tarball(t,
		entry{name: "picontrol_1.2.3_linux_arm64/", typ: tar.TypeDir},
		entry{name: "picontrol_1.2.3_linux_arm64/install.sh", body: "#!/bin/sh\n", typ: tar.TypeReg},
		entry{name: "picontrol_1.2.3_linux_arm64/deploy/picontrol.service", body: "[Unit]\n", typ: tar.TypeReg},
	)
}

func TestAssetName(t *testing.T) {
	for tag, want := range map[string]string{
		"v1.2.3":      "picontrol_1.2.3_linux_arm64.tar.gz",
		"v1.2.3-rc.1": "picontrol_1.2.3-rc.1_linux_arm64.tar.gz",
	} {
		if got := AssetName(tag); got != want {
			t.Errorf("AssetName(%q) = %q, want %q", tag, got, want)
		}
	}
}

func TestLookup(t *testing.T) {
	c := fakeGitHub(t, nil, "")
	ctx := context.Background()
	r, err := c.Latest(ctx)
	if err != nil || r.Tag != "v1.2.3" {
		t.Fatalf("Latest() = %+v, %v", r, err)
	}
	r, err = c.ByTag(ctx, "v1.2.3")
	if err != nil || r.Tag != "v1.2.3" {
		t.Fatalf("ByTag(v1.2.3) = %+v, %v", r, err)
	}
	if _, err := c.ByTag(ctx, "v9.9.9"); !errors.Is(err, ErrNotFound) {
		t.Errorf("ByTag(v9.9.9) error = %v, want ErrNotFound", err)
	}
	if _, err := r.Asset("nope.tar.gz"); err == nil || !strings.Contains(err.Error(), "nope.tar.gz") {
		t.Errorf("Asset(nope.tar.gz) error = %v, want one naming it", err)
	}
}

func TestFetch(t *testing.T) {
	tgz := goodRelease(t)
	c := fakeGitHub(t, tgz, sumLine([]byte("other"), "other.tar.gz")+sumLine(tgz, AssetName("v1.2.3")))
	ctx := context.Background()
	r, err := c.Latest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	folder, err := c.Fetch(ctx, r, dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "picontrol_1.2.3_linux_arm64"); folder != want {
		t.Errorf("Fetch() = %s, want %s", folder, want)
	}
	if b, err := os.ReadFile(filepath.Join(folder, "deploy/picontrol.service")); err != nil || string(b) != "[Unit]\n" {
		t.Errorf("unpacked unit = %q, %v", b, err)
	}
}

func TestFetchBadChecksum(t *testing.T) {
	c := fakeGitHub(t, goodRelease(t), sumLine([]byte("something else"), AssetName("v1.2.3")))
	r, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	_, err = c.Fetch(context.Background(), r, dir)
	if err == nil || !strings.Contains(err.Error(), "doesn't match") {
		t.Fatalf("Fetch() error = %v, want a checksum mismatch", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "picontrol_1.2.3_linux_arm64")); err == nil {
		t.Error("unpacked despite the bad checksum")
	}
}

func TestVerifySHA256(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.tar.gz")
	data := []byte("data")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := VerifySHA256(path, []byte(sumLine(data, "a.tar.gz"))); err != nil {
		t.Errorf("matching sum: %v", err)
	}
	// shasum -b marks binary files with *.
	if err := VerifySHA256(path, []byte(strings.Replace(sumLine(data, "a.tar.gz"), "  ", " *", 1))); err != nil {
		t.Errorf("sum with *: %v", err)
	}
	if err := VerifySHA256(path, []byte(sumLine(data, "b.tar.gz"))); err == nil || !strings.Contains(err.Error(), "isn't listed") {
		t.Errorf("unlisted file: error = %v", err)
	}
}

func TestUntarRefusesUnsafePaths(t *testing.T) {
	for _, name := range []string{"../x", "/etc/x", "a/../../x"} {
		tgz := tarball(t, entry{name: name, body: "x", typ: tar.TypeReg})
		if err := Untar(bytes.NewReader(tgz), t.TempDir()); err == nil {
			t.Errorf("Untar(%s) succeeded, want an error", name)
		}
	}
}

func TestUntarSkipsLinks(t *testing.T) {
	dir := t.TempDir()
	tgz := tarball(t,
		entry{name: "link", body: "/etc/passwd", typ: tar.TypeSymlink},
		entry{name: "file", body: "x", typ: tar.TypeReg},
	)
	if err := Untar(bytes.NewReader(tgz), dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "link")); err == nil {
		t.Error("the symlink was created")
	}
	if _, err := os.Stat(filepath.Join(dir, "file")); err != nil {
		t.Error(err)
	}
}
