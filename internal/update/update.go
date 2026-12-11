// Package update finds picontrol's releases on GitHub, downloads one,
// checks it against its SHA256SUMS and unpacks it (D14). Installing the
// unpacked release is up to the caller, which runs its install.sh.
package update

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultAPI is the GitHub API base URL of picontrol's repository.
const DefaultAPI = "https://api.github.com/repos/stefankn/picontrol"

// SumsName is the checksum file published with every release (D13).
const SumsName = "SHA256SUMS"

// ErrNotFound is returned when GitHub has no such release.
var ErrNotFound = errors.New("no such release")

// Release is a published GitHub release.
type Release struct {
	Tag    string  `json:"tag_name"`
	URL    string  `json:"html_url"`
	Assets []Asset `json:"assets"`
}

// Asset is a file attached to a release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

// Asset returns the release's asset with the given name.
func (r Release) Asset(name string) (Asset, error) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, nil
		}
	}
	return Asset{}, fmt.Errorf("release %s has no asset %s", r.Tag, name)
}

// AssetName is the name of the release tarball for a tag, as `just dist`
// names it: v1.2.3 gives picontrol_1.2.3_linux_arm64.tar.gz.
func AssetName(tag string) string {
	return "picontrol_" + strings.TrimPrefix(tag, "v") + "_linux_arm64.tar.gz"
}

// Client talks to GitHub. The zero value uses DefaultAPI.
type Client struct {
	API       string       // base URL of the repository in the API; DefaultAPI if empty
	HTTP      *http.Client // nil means a client with a 5-minute timeout
	UserAgent string       // GitHub requires one; "picontrol" if empty
}

// Latest returns the latest release. GitHub leaves pre-releases out.
func (c *Client) Latest(ctx context.Context) (Release, error) {
	return c.release(ctx, "/releases/latest", "the latest release")
}

// ByTag returns the release with the given tag.
func (c *Client) ByTag(ctx context.Context, tag string) (Release, error) {
	return c.release(ctx, "/releases/tags/"+url.PathEscape(tag), tag)
}

func (c *Client) release(ctx context.Context, path, what string) (Release, error) {
	api := c.API
	if api == "" {
		api = DefaultAPI
	}
	resp, err := c.get(ctx, api+path, "application/vnd.github+json")
	if err != nil {
		return Release{}, fmt.Errorf("looking up %s: %w", what, err)
	}
	defer resp.Body.Close()
	var r Release
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		return Release{}, fmt.Errorf("looking up %s: %w", what, err)
	}
	if r.Tag == "" {
		return Release{}, fmt.Errorf("looking up %s: the answer has no tag_name", what)
	}
	return r, nil
}

// get sends a GET request and returns the response if its status is 200.
// A 404 gives ErrNotFound.
func (c *Client) get(ctx context.Context, url, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	ua := c.UserAgent
	if ua == "" {
		ua = "picontrol"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", accept)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 5 * time.Minute}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		resp.Body.Close()
		return nil, ErrNotFound
	case resp.StatusCode != http.StatusOK:
		resp.Body.Close()
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return resp, nil
}

// Download saves an asset in dir under its own name and returns the path.
func (c *Client) Download(ctx context.Context, a Asset, dir string) (string, error) {
	resp, err := c.get(ctx, a.URL, "application/octet-stream")
	if err != nil {
		return "", fmt.Errorf("downloading %s: %w", a.Name, err)
	}
	defer resp.Body.Close()
	path := filepath.Join(dir, filepath.Base(a.Name))
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return "", fmt.Errorf("downloading %s: %w", a.Name, err)
	}
	return path, f.Close()
}

// Fetch downloads the release's tarball and SHA256SUMS into dir, checks
// the tarball and unpacks it there. It returns the unpacked release's
// folder, which holds install.sh.
func (c *Client) Fetch(ctx context.Context, r Release, dir string) (string, error) {
	name := AssetName(r.Tag)
	tarball, err := r.Asset(name)
	if err != nil {
		return "", err
	}
	sumsAsset, err := r.Asset(SumsName)
	if err != nil {
		return "", err
	}
	tarPath, err := c.Download(ctx, tarball, dir)
	if err != nil {
		return "", err
	}
	sumsPath, err := c.Download(ctx, sumsAsset, dir)
	if err != nil {
		return "", err
	}
	sums, err := os.ReadFile(sumsPath)
	if err != nil {
		return "", err
	}
	if err := VerifySHA256(tarPath, sums); err != nil {
		return "", err
	}
	f, err := os.Open(tarPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := Untar(f, dir); err != nil {
		return "", fmt.Errorf("unpacking %s: %w", name, err)
	}
	folder := filepath.Join(dir, strings.TrimSuffix(name, ".tar.gz"))
	if _, err := os.Stat(filepath.Join(folder, "install.sh")); err != nil {
		return "", fmt.Errorf("%s has no install.sh: %w", name, err)
	}
	return folder, nil
}

// VerifySHA256 checks the file at path against its line in sums, in the
// format sha256sum and shasum write.
func VerifySHA256(path string, sums []byte) error {
	name := filepath.Base(path)
	var want string
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			want = strings.ToLower(fields[0])
			break
		}
	}
	if want == "" {
		return fmt.Errorf("%s isn't listed in %s", name, SumsName)
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		return fmt.Errorf("checksum of %s doesn't match %s: got %s, want %s", name, SumsName, got, want)
	}
	return nil
}

// Untar unpacks a gzipped tarball into dir. It only writes directories
// and regular files, skips anything else (such as links), and refuses
// paths that would end up outside dir.
func Untar(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if !filepath.IsLocal(hdr.Name) {
			return fmt.Errorf("unsafe path in the archive: %s", hdr.Name)
		}
		path := filepath.Join(dir, hdr.Name)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, hdr.FileInfo().Mode().Perm())
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		}
	}
}
