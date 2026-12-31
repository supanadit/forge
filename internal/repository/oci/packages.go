// Package oci implements an OCI Distribution v2 package client for pulling,
// verifying, unpacking, and receipt-removing FROM scratch forge package images.
package oci

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/internal/repository"
)

const (
	receiptRelDir = "var/lib/forge/installed"

	mediaOCIIndex     = "application/vnd.oci.image.index.v1+json"
	mediaOCIManifest  = "application/vnd.oci.image.manifest.v1+json"
	mediaDockerList   = "application/vnd.docker.distribution.manifest.list.v2+json"
	mediaDockerManif  = "application/vnd.docker.distribution.manifest.v2+json"
	acceptManifestHdr = mediaOCIIndex + ", " + mediaOCIManifest + ", " + mediaDockerList + ", " + mediaDockerManif
)

// PackagesRepository pulls and removes forge OCI package images using receipts.
type PackagesRepository struct {
	client *http.Client
	token  string

	mu     sync.Mutex
	tokens map[string]string
}

// NewPackagesRepository creates an OCI package repository backed by net/http.
func NewPackagesRepository() *PackagesRepository {
	return &PackagesRepository{
		client: &http.Client{Timeout: 2 * time.Minute},
		token:  os.Getenv("FORGE_REGISTRY_TOKEN"),
		tokens: map[string]string{},
	}
}

// Install resolves specs (including transitive receipt deps), skips packages
// already installed at matching version/ABI, verifies layer digests, unpacks
// layers into root, and enforces ABI compatibility.
func (r *PackagesRepository) Install(ctx context.Context, req domain.OCIInstallRequest) ([]string, error) {
	if len(req.Specs) == 0 {
		return nil, nil
	}
	root := req.Registry.Root
	if root == "" {
		root = "/"
	}
	arch := req.Registry.Arch
	if arch == "" {
		arch = runtime.GOARCH
	}

	visited := map[string]bool{}
	var installed []string
	queue := append([]string(nil), req.Specs...)

	for len(queue) > 0 {
		spec := queue[0]
		queue = queue[1:]

		ref, err := parsePackageRef(spec, req.Registry.URL)
		if err != nil {
			return installed, err
		}
		key := ref.host + "/" + ref.repo + ":" + ref.tag
		if visited[key] {
			continue
		}
		visited[key] = true

		// Check local receipt idempotency when spec names a known package.
		if name := ref.packageName(); name != "" {
			if rec, ok := readReceipt(root, name); ok {
				verMatch := ref.tagMatchesVersion(rec.Version)
				abiMatch := req.Registry.ABI == "" || rec.ABI == "" || rec.ABI == req.Registry.ABI
				if verMatch && abiMatch {
					installed = append(installed, rec.Name)
					for _, dep := range rec.Deps {
						if dep != "" {
							queue = append(queue, dep)
						}
					}
					continue
				}
			}
		}

		if req.Verbose {
			fmt.Printf("  ↓ oci pull %s/%s:%s (%s)\n", ref.host, ref.repo, ref.tag, arch)
		}
		before := snapshotReceipts(root)
		if err := r.pullAndExtract(ctx, ref, arch, root); err != nil {
			return installed, fmt.Errorf("oci install %s: %w", spec, err)
		}
		newRecs := diffReceipts(root, before)
		for _, rec := range newRecs {
			if req.Registry.ABI != "" && rec.ABI != "" && rec.ABI != req.Registry.ABI {
				_ = r.Remove(ctx, []string{rec.Name}, root, req.Verbose)
				return installed, fmt.Errorf("package %s@%s has ABI %q, incompatible with registry ABI %q", rec.Name, rec.Version, rec.ABI, req.Registry.ABI)
			}
			installed = append(installed, rec.Name)
			for _, dep := range rec.Deps {
				if dep != "" {
					queue = append(queue, dep)
				}
			}
		}
	}
	return installed, nil
}

// Remove deletes receipts and files belonging to names, preserving any path
// still owned by another installed receipt.
func (r *PackagesRepository) Remove(_ context.Context, names []string, root string, verbose bool) error {
	if len(names) == 0 {
		return nil
	}
	if root == "" {
		root = "/"
	}
	recDir := filepath.Join(root, receiptRelDir)
	entries, err := os.ReadDir(recDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}

	removeSet := make(map[string]bool, len(names))
	for _, n := range names {
		base := n
		if b, _, ok := strings.Cut(base, "@"); ok {
			base = b
		}
		if b, _, ok := strings.Cut(base, ":"); ok {
			base = b
		}
		removeSet[base] = true
		removeSet[n] = true
	}

	protected := map[string]bool{}
	var targets []struct {
		file string
		rec  domain.PackageReceipt
	}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		p := filepath.Join(recDir, e.Name())
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rec, err := repository.DecodeReceipt(raw)
		if err != nil {
			return err
		}
		stem := strings.TrimSuffix(e.Name(), ".json")
		if removeSet[rec.Name] || removeSet[stem] {
			targets = append(targets, struct {
				file string
				rec  domain.PackageReceipt
			}{file: p, rec: rec})
			continue
		}
		for _, f := range rec.Files {
			protected[filepath.Clean(f.Path)] = true
		}
	}

	for _, t := range targets {
		if verbose {
			fmt.Printf("  - oci remove %s\n", t.rec.Name)
		}
		for _, f := range t.rec.Files {
			clean := filepath.Clean(f.Path)
			if protected[clean] {
				continue
			}
			full, err := safeJoinRoot(root, clean)
			if err != nil {
				continue
			}
			_ = os.Remove(full)
		}
		_ = os.Remove(t.file)
	}
	return nil
}

type packageRef struct {
	scheme string
	host   string
	repo   string
	tag    string
}

func (p packageRef) packageName() string {
	idx := strings.LastIndexByte(p.repo, '/')
	if idx < 0 {
		return p.repo
	}
	return p.repo[idx+1:]
}

func (p packageRef) tagMatchesVersion(ver string) bool {
	if ver == "" {
		return false
	}
	return p.tag == ver || strings.HasPrefix(p.tag, ver+"-")
}

func parsePackageRef(spec, registryURL string) (packageRef, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return packageRef{}, fmt.Errorf("empty package spec")
	}

	scheme := "https"
	raw := strings.TrimPrefix(spec, "oci://")
	if strings.HasPrefix(raw, "http://") {
		scheme = "http"
		raw = strings.TrimPrefix(raw, "http://")
	} else if strings.HasPrefix(raw, "https://") {
		raw = strings.TrimPrefix(raw, "https://")
	}

	// Short spec like "openssl@3.0.22-r1" or "openssl:3.0.22-r1" uses registryURL.
	if !strings.Contains(raw, "/") {
		if registryURL == "" {
			return packageRef{}, fmt.Errorf("package spec %q requires [registry].url", spec)
		}
		regScheme, regHost, regPrefix := parseRegistryURL(registryURL)
		scheme = regScheme
		name, tag, ok := splitNameTag(raw)
		if !ok {
			tag = "latest"
		}
		repo := name
		if regPrefix != "" {
			repo = strings.Trim(regPrefix, "/") + "/" + name
		}
		return packageRef{scheme: scheme, host: regHost, repo: repo, tag: tag}, nil
	}

	host, rest, ok := strings.Cut(raw, "/")
	if !ok || host == "" || rest == "" {
		return packageRef{}, fmt.Errorf("invalid OCI package reference %q", spec)
	}
	if strings.HasPrefix(host, "127.0.0.1") || strings.HasPrefix(host, "localhost") {
		if !strings.HasPrefix(spec, "https://") {
			scheme = "http"
		}
	}
	repo, tag := rest, "latest"
	if at := strings.LastIndex(rest, "@"); at > 0 {
		repo, tag = rest[:at], rest[at+1:]
	} else if colon := strings.LastIndex(rest, ":"); colon > strings.LastIndex(rest, "/") {
		repo, tag = rest[:colon], rest[colon+1:]
	}
	return packageRef{scheme: scheme, host: host, repo: repo, tag: tag}, nil
}

func parseRegistryURL(raw string) (scheme, host, prefix string) {
	scheme = "https"
	clean := strings.TrimPrefix(raw, "oci://")
	if strings.HasPrefix(clean, "http://") {
		scheme = "http"
		clean = strings.TrimPrefix(clean, "http://")
	} else if strings.HasPrefix(clean, "https://") {
		clean = strings.TrimPrefix(clean, "https://")
	}
	host, prefix, _ = strings.Cut(strings.TrimSuffix(clean, "/"), "/")
	if scheme == "https" && (strings.HasPrefix(host, "127.0.0.1") || strings.HasPrefix(host, "localhost")) && !strings.HasPrefix(raw, "https://") {
		scheme = "http"
	}
	return scheme, host, prefix
}

func splitNameTag(raw string) (name, tag string, ok bool) {
	if n, t, found := strings.Cut(raw, "@"); found {
		return n, t, true
	}
	if n, t, found := strings.Cut(raw, ":"); found {
		return n, t, true
	}
	return raw, "", false
}

type ociIndex struct {
	Manifests []struct {
		MediaType string `json:"mediaType"`
		Digest    string `json:"digest"`
		Platform  struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
		} `json:"platform"`
	} `json:"manifests"`
}

type ociManifest struct {
	Layers []struct {
		MediaType string `json:"mediaType"`
		Digest    string `json:"digest"`
	} `json:"layers"`
}

func (r *PackagesRepository) pullAndExtract(ctx context.Context, ref packageRef, arch, root string) error {
	manifestURL := fmt.Sprintf("%s://%s/v2/%s/manifests/%s", ref.scheme, ref.host, ref.repo, ref.tag)
	body, err := r.getWithAuth(ctx, ref, manifestURL, acceptManifestHdr)
	if err != nil {
		return err
	}
	defer body.Close()
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}

	var idx ociIndex
	if err := json.Unmarshal(data, &idx); err == nil && len(idx.Manifests) > 0 {
		var digest string
		for _, m := range idx.Manifests {
			if m.Platform.OS == "linux" && m.Platform.Architecture == arch {
				digest = m.Digest
				break
			}
		}
		if digest == "" {
			return fmt.Errorf("no linux/%s manifest found in index", arch)
		}
		platURL := fmt.Sprintf("%s://%s/v2/%s/manifests/%s", ref.scheme, ref.host, ref.repo, digest)
		pb, err := r.getWithAuth(ctx, ref, platURL, acceptManifestHdr)
		if err != nil {
			return err
		}
		defer pb.Close()
		data, err = io.ReadAll(pb)
		if err != nil {
			return err
		}
	}

	var m ociManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return fmt.Errorf("parse manifest: %w", err)
	}
	if len(m.Layers) == 0 {
		return fmt.Errorf("manifest has no layers")
	}

	for _, layer := range m.Layers {
		blobURL := fmt.Sprintf("%s://%s/v2/%s/blobs/%s", ref.scheme, ref.host, ref.repo, layer.Digest)
		lb, err := r.getWithAuth(ctx, ref, blobURL, "*/*")
		if err != nil {
			return err
		}
		err = extractLayerStream(lb, layer.Digest, root)
		_ = lb.Close()
		if err != nil {
			return fmt.Errorf("layer %s: %w", layer.Digest, err)
		}
	}
	return nil
}

func (r *PackagesRepository) getWithAuth(ctx context.Context, ref packageRef, targetURL, accept string) (io.ReadCloser, error) {
	token := r.currentToken(ref)
	resp, err := r.doGet(ctx, targetURL, accept, token)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusUnauthorized {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			_ = resp.Body.Close()
			return nil, fmt.Errorf("GET %s: status %d: %s", targetURL, resp.StatusCode, strings.TrimSpace(string(snippet)))
		}
		return resp.Body, nil
	}
	wwwAuth := resp.Header.Get("WWW-Authenticate")
	_ = resp.Body.Close()

	newTok, err := r.fetchBearerToken(ctx, wwwAuth)
	if err != nil {
		return nil, fmt.Errorf("auth %s: %w", ref.host, err)
	}
	r.setCachedToken(ref, newTok)

	retry, err := r.doGet(ctx, targetURL, accept, newTok)
	if err != nil {
		return nil, err
	}
	if retry.StatusCode < 200 || retry.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(retry.Body, 512))
		_ = retry.Body.Close()
		return nil, fmt.Errorf("GET %s: status %d: %s", targetURL, retry.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return retry.Body, nil
}

func (r *PackagesRepository) doGet(ctx context.Context, targetURL, accept, token string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return r.client.Do(req)
}

func (r *PackagesRepository) currentToken(ref packageRef) string {
	if r.token != "" {
		return r.token
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tokens[ref.host+"/"+ref.repo]
}

func (r *PackagesRepository) setCachedToken(ref packageRef, token string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tokens[ref.host+"/"+ref.repo] = token
}

var authParamRe = regexp.MustCompile(`([a-zA-Z]+)="([^"]*)"`)

func (r *PackagesRepository) fetchBearerToken(ctx context.Context, header string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(header), "bearer ") {
		return "", fmt.Errorf("unsupported WWW-Authenticate header %q", header)
	}
	params := map[string]string{}
	for _, m := range authParamRe.FindAllStringSubmatch(header, -1) {
		params[strings.ToLower(m[1])] = m[2]
	}
	realm := params["realm"]
	if realm == "" {
		return "", fmt.Errorf("missing realm in WWW-Authenticate header")
	}
	u, err := url.Parse(realm)
	if err != nil {
		return "", err
	}
	q := u.Query()
	if s := params["service"]; s != "" {
		q.Set("service", s)
	}
	if sc := params["scope"]; sc != "" {
		q.Set("scope", sc)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("token endpoint status %d", resp.StatusCode)
	}
	var payload struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", err
	}
	if payload.Token != "" {
		return payload.Token, nil
	}
	return payload.AccessToken, nil
}

func extractLayerStream(body io.Reader, expectedDigest, root string) error {
	h := sha256.New()
	tee := io.TeeReader(body, h)
	br := bufio.NewReader(tee)

	var tarReader io.Reader = br
	var gz *gzip.Reader
	if magic, err := br.Peek(2); err == nil && len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err = gzip.NewReader(br)
		if err != nil {
			return err
		}
		defer gz.Close()
		tarReader = gz
	}

	tr := tar.NewReader(tarReader)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		dest, err := safeJoinRoot(root, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dest, os.FileMode(hdr.Mode).Perm()); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode).Perm())
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, tr); err != nil {
				_ = f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			_ = os.Remove(dest)
			if err := os.Symlink(hdr.Linkname, dest); err != nil {
				return err
			}
		case tar.TypeLink:
			target, err := safeJoinRoot(root, hdr.Linkname)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				return err
			}
			_ = os.Remove(dest)
			if err := os.Link(target, dest); err != nil {
				return err
			}
		}
	}
	// Drain trailing bytes so digest matches the full compressed blob.
	_, _ = io.Copy(io.Discard, tee)

	if expectedDigest != "" && strings.HasPrefix(expectedDigest, "sha256:") {
		want := strings.TrimPrefix(expectedDigest, "sha256:")
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, want) {
			return fmt.Errorf("digest mismatch: got sha256:%s, want %s", got, expectedDigest)
		}
	}
	return nil
}

func safeJoinRoot(root, name string) (string, error) {
	cleanRoot := filepath.Clean(root)
	cleanName := filepath.Clean("/" + strings.TrimPrefix(name, "./"))
	dest := filepath.Join(cleanRoot, strings.TrimPrefix(cleanName, "/"))
	if cleanRoot != "/" && dest != cleanRoot && !strings.HasPrefix(dest, cleanRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("archive entry escapes root: %q", name)
	}
	return dest, nil
}

func readReceipt(root, name string) (domain.PackageReceipt, bool) {
	raw, err := os.ReadFile(filepath.Join(root, receiptRelDir, name+".json"))
	if err != nil {
		return domain.PackageReceipt{}, false
	}
	rec, err := repository.DecodeReceipt(raw)
	if err != nil || rec.Name == "" {
		return domain.PackageReceipt{}, false
	}
	return rec, true
}

func snapshotReceipts(root string) map[string]string {
	snap := map[string]string{}
	dir := filepath.Join(root, receiptRelDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return snap
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if raw, err := os.ReadFile(filepath.Join(dir, e.Name())); err == nil {
			sum := sha256.Sum256(raw)
			snap[e.Name()] = hex.EncodeToString(sum[:])
		}
	}
	return snap
}

func diffReceipts(root string, before map[string]string) []domain.PackageReceipt {
	var out []domain.PackageReceipt
	dir := filepath.Join(root, receiptRelDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		sum := sha256.Sum256(raw)
		if prev, ok := before[e.Name()]; ok && prev == hex.EncodeToString(sum[:]) {
			continue
		}
		if rec, err := repository.DecodeReceipt(raw); err == nil && rec.Name != "" {
			out = append(out, rec)
		}
	}
	return out
}
