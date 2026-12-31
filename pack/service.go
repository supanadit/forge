// Package pack builds a manifest into a staged DESTDIR, splits runtime and
// -dev outputs, strips runtime ELFs, records ELF/ABI metadata, and writes
// /var/lib/forge/installed/<name>.json receipts.
package pack

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"regexp"
	"runtime"
	"strings"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/interpolation"
)

// PackManifestReader loads a resolved manifest from a path.
//
//go:generate mockery --name PackManifestReader
type PackManifestReader interface {
	Load(ctx context.Context, path string) (domain.Manifest, error)
}

// PackBuilder executes a manifest build into a staged DESTDIR.
//
//go:generate mockery --name PackBuilder
type PackBuilder interface {
	Build(ctx context.Context, manifestPath string, opts domain.BuildOptions) (domain.BuildResult, error)
}

// PackWriter splits a staged DESTDIR into runtime and -dev directories and
// writes package receipts.
//
//go:generate mockery --name PackWriter
type PackWriter interface {
	WritePackage(ctx context.Context, req domain.PackWriteRequest) (domain.PackResult, error)
}

// Service orchestrates `forge pack`.
type Service struct {
	manifest PackManifestReader
	builder  PackBuilder
	writer   PackWriter
}

// NewService constructs a pack service.
func NewService(m PackManifestReader, b PackBuilder, w PackWriter) *Service {
	return &Service{manifest: m, builder: b, writer: w}
}

// Pack builds manifestPath into a temporary DESTDIR, splits runtime and -dev
// trees into opts.OutDir, and writes receipts.
func (s *Service) Pack(ctx context.Context, manifestPath string, opts domain.PackOptions) (domain.PackResult, error) {
	if strings.TrimSpace(opts.OutDir) == "" {
		return domain.PackResult{}, fmt.Errorf("pack: --out directory is required")
	}
	m, err := s.manifest.Load(ctx, manifestPath)
	if err != nil {
		return domain.PackResult{}, err
	}

	stageDir, err := os.MkdirTemp("", "forge-pack-stage-*")
	if err != nil {
		return domain.PackResult{}, fmt.Errorf("pack: create stage dir: %w", err)
	}
	defer os.RemoveAll(stageDir)

	buildRes, err := s.builder.Build(ctx, manifestPath, domain.BuildOptions{
		Parallel:     opts.Parallel,
		FailFast:     true,
		Verbose:      opts.Verbose,
		VarOverrides: opts.VarOverrides,
		CacheDir:     opts.CacheDir,
		NoCache:      opts.NoCache,
		PkgManager:   opts.PkgManager,
		Slim:         false,
		DestDir:      stageDir,
	})
	if err != nil {
		return domain.PackResult{BuildResult: buildRes}, err
	}

	vars := resolveVars(m.Vars, opts.VarOverrides)
	receipt := buildReceiptMetadata(m, vars, opts)

	res, err := s.writer.WritePackage(ctx, domain.PackWriteRequest{
		StageDir: stageDir,
		OutDir:   opts.OutDir,
		SplitDev: !opts.NoDev,
		Receipt:  receipt,
	})
	if err != nil {
		res.BuildResult = buildRes
		return res, err
	}
	res.BuildResult = buildRes
	return res, nil
}

func buildReceiptMetadata(m domain.Manifest, vars map[string]string, opts domain.PackOptions) domain.PackageReceipt {
	lookup := interpolation.EnvLookup(vars)
	name := m.Project.Name
	if name == "" {
		name = "package"
	}

	ver := opts.Version
	lic := opts.License
	var rawURL, checksumVal string
	for _, st := range m.Steps {
		for _, op := range st.Ops {
			if op.SourceInstall != nil {
				u := interpolation.Replace(op.SourceInstall.URL, lookup)
				if rawURL == "" {
					rawURL = u
				}
				if ver == "" {
					ver = interpolation.Replace(op.SourceInstall.Version, lookup)
					if ver == "" && op.SourceInstall.Ref != "" {
						ver = interpolation.Replace(op.SourceInstall.Ref, lookup)
					}
					if ver == "" {
						ver = inferVersionFromURL(u)
					}
				}
				if lic == "" {
					lic = interpolation.Replace(op.SourceInstall.License, lookup)
				}
				if checksumVal == "" {
					checksumVal = interpolation.Replace(op.SourceInstall.Checksum, lookup)
				}
			}
			if op.BinaryInstall != nil {
				u := interpolation.Replace(op.BinaryInstall.URL, lookup)
				if rawURL == "" {
					rawURL = u
				}
				if ver == "" {
					ver = interpolation.Replace(op.BinaryInstall.Version, lookup)
					if ver == "" {
						ver = inferVersionFromURL(u)
					}
				}
				if lic == "" {
					lic = interpolation.Replace(op.BinaryInstall.License, lookup)
				}
			}
		}
	}

	arch := opts.Arch
	if arch == "" {
		arch = vars["ARCH"]
	}
	if arch == "" {
		arch = runtime.GOARCH
	}

	abi := opts.ABI
	if abi == "" {
		abi = vars["FORGE_ABI"]
	}
	if abi == "" {
		abi = "v1"
	}

	return domain.PackageReceipt{
		Name:      name,
		Version:   ver,
		Arch:      arch,
		ABI:       abi,
		License:   lic,
		Origin:    "forge-source",
		PURL:      packagePURL(name, rawURL, ver),
		SourceURL: rawURL,
		SHA256:    checksumVal,
		Deps:      opts.Deps,
	}
}

func packagePURL(name, rawURL, ver string) string {
	if u, err := url.Parse(rawURL); err == nil && strings.EqualFold(u.Host, "github.com") {
		parts := strings.Split(strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/"), "/")
		if len(parts) >= 2 {
			p := fmt.Sprintf("pkg:github/%s/%s", parts[0], parts[1])
			if ver != "" {
				p += "@" + url.QueryEscape(ver)
			}
			return p
		}
	}
	p := "pkg:generic/" + url.PathEscape(name)
	if ver != "" {
		p += "@" + url.QueryEscape(ver)
	}
	if rawURL != "" {
		p += "?download_url=" + url.QueryEscape(rawURL)
	}
	return p
}

var versionRe = regexp.MustCompile(`[-_v](\d+\.\d+(?:\.\d+)?(?:[-._a-zA-Z0-9]+)?)`)

func inferVersionFromURL(rawURL string) string {
	base := path.Base(rawURL)
	for _, suf := range []string{".tar.gz", ".tgz", ".tar.xz", ".tar.bz2", ".zip", ".git"} {
		base = strings.TrimSuffix(base, suf)
	}
	if m := versionRe.FindStringSubmatch(base); len(m) == 2 {
		return m[1]
	}
	return ""
}

func resolveVars(manifestVars map[string]string, overrides []string) map[string]string {
	merged := interpolation.MergeVars(manifestVars, interpolation.EnvToVars(os.Environ()))
	for _, kv := range overrides {
		if k, v, ok := strings.Cut(kv, "="); ok {
			merged[k] = v
		}
	}
	return merged
}
