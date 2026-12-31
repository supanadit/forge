// Package sbom generates CycloneDX-ready software bills of materials from
// forge manifests and build results for license and vulnerability auditing.
package sbom

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/supanadit/forge/domain"
	"github.com/supanadit/forge/pkg/checksum"
	"github.com/supanadit/forge/pkg/interpolation"
	"github.com/supanadit/forge/pkg/packaging"
	"github.com/supanadit/forge/pkg/version"
)

// ToolVersion is the forge version stamped into SBOM metadata. Release builds
// override it via -ldflags "-X github.com/supanadit/forge/sbom.ToolVersion=...".
var ToolVersion = "dev"

func resolveToolVersion() string {
	if ToolVersion != "" && ToolVersion != "dev" {
		return ToolVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// SBOMManifestReader loads a resolved manifest from a path.
//
//go:generate mockery --name SBOMManifestReader
type SBOMManifestReader interface {
	Load(ctx context.Context, path string) (domain.Manifest, error)
}

// SBOMWriter persists a generated SBOM document (e.g. CycloneDX 1.5 JSON).
//
//go:generate mockery --name SBOMWriter
type SBOMWriter interface {
	Write(path string, doc domain.SBOMDocument) error
}

// ReceiptReader loads installed forge package receipts from disk.
//
//go:generate mockery --name ReceiptReader
type ReceiptReader interface {
	ReadReceipts(dir string) ([]domain.PackageReceipt, error)
}

// Service builds and writes SBOM documents.
type Service struct {
	reader   SBOMManifestReader
	writer   SBOMWriter
	receipts ReceiptReader
}

// NewService creates an SBOM service.
func NewService(r SBOMManifestReader, w SBOMWriter, rr ReceiptReader) *Service {
	return &Service{reader: r, writer: w, receipts: rr}
}

// Generate loads manifestPath (when non-empty), resolves variables, merges
// installed package receipts, builds the SBOM document, and writes it to
// opts.OutputPath when non-empty.
func (s *Service) Generate(ctx context.Context, manifestPath string, opts domain.SBOMOptions) (domain.SBOMDocument, error) {
	var m domain.Manifest
	if manifestPath != "" {
		var err error
		m, err = s.reader.Load(ctx, manifestPath)
		if err != nil {
			return domain.SBOMDocument{}, err
		}
	} else {
		m.Project = domain.Project{Name: "image"}
	}
	return s.GenerateFromManifest(ctx, domain.SBOMInput{
		Manifest: m,
		Vars:     resolveVars(m.Vars, opts.VarOverrides),
		Options:  opts,
	})
}

// GenerateFromManifest builds an SBOM from an already-loaded manifest and
// optional step source directories (for license-file auto-detection), writing
// to in.Options.OutputPath when non-empty.
func (s *Service) GenerateFromManifest(_ context.Context, in domain.SBOMInput) (domain.SBOMDocument, error) {
	m := in.Manifest
	col := &collector{
		vars:     in.Vars,
		lookup:   interpolation.EnvLookup(in.Vars),
		mgrID:    detectManagerID(in.Options.PkgManager),
		stepRefs: make(map[string][]string, len(m.Steps)),
		seenRef:  map[string]bool{},
	}

	doc := domain.SBOMDocument{
		Project:     m.Project,
		GeneratedAt: time.Now().UTC(),
		ToolVersion: resolveToolVersion(),
	}
	col.doc = &doc

	for _, st := range m.Steps {
		for _, op := range st.Ops {
			col.collect(st.Name, op, in.SourceDirs[st.Name])
		}
	}

	receiptDir := in.Options.ReceiptDir
	if receiptDir == "" {
		receiptDir = "/var/lib/forge/installed"
	}
	var receiptDeps []domain.SBOMDependency
	if s.receipts != nil {
		recs, err := s.receipts.ReadReceipts(receiptDir)
		if err != nil {
			return domain.SBOMDocument{}, err
		}
		receiptDeps = col.collectReceipts(recs)
	}

	rootRef := "forge:project:" + m.Project.Name
	if m.Project.Name == "" {
		rootRef = "forge:project:root"
	}
	var rootDeps []string
	for _, c := range doc.Components {
		rootDeps = append(rootDeps, c.Ref)
	}
	doc.Dependencies = append(doc.Dependencies, domain.SBOMDependency{Ref: rootRef, DependsOn: rootDeps})
	doc.Dependencies = append(doc.Dependencies, receiptDeps...)

	for _, st := range m.Steps {
		var depRefs []string
		for _, dep := range st.DependsOn {
			depRefs = append(depRefs, col.stepRefs[dep]...)
		}
		if len(depRefs) == 0 {
			continue
		}
		for _, ref := range col.stepRefs[st.Name] {
			doc.Dependencies = append(doc.Dependencies, domain.SBOMDependency{Ref: ref, DependsOn: depRefs})
		}
	}

	if in.Options.OutputPath != "" {
		if err := s.writer.Write(in.Options.OutputPath, doc); err != nil {
			return domain.SBOMDocument{}, err
		}
	}
	return doc, nil
}

type collector struct {
	vars     map[string]string
	lookup   interpolation.Lookup
	mgrID    string
	doc      *domain.SBOMDocument
	stepRefs map[string][]string
	seenRef  map[string]bool
}

func (c *collector) add(stepName string, comp domain.SBOMComponent) {
	if c.seenRef[comp.Ref] {
		return
	}
	c.seenRef[comp.Ref] = true
	c.doc.Components = append(c.doc.Components, comp)
	if stepName != "" {
		c.stepRefs[stepName] = append(c.stepRefs[stepName], comp.Ref)
	}
}

func (c *collector) collectReceipts(recs []domain.PackageReceipt) []domain.SBOMDependency {
	if len(recs) == 0 {
		return nil
	}
	seenNameVer := make(map[string]bool, len(c.doc.Components))
	for _, existing := range c.doc.Components {
		seenNameVer[existing.Name+"@"+existing.Version] = true
	}

	refByName := make(map[string]string, len(recs))
	refByNameVer := make(map[string]string, len(recs))
	for _, r := range recs {
		ref := fmt.Sprintf("forge:pkg:%s", r.Name)
		if r.Version != "" {
			ref += "@" + r.Version
		}
		refByName[r.Name] = ref
		if r.Version != "" {
			refByNameVer[r.Name+"@"+r.Version] = ref
		}
		if seenNameVer[r.Name+"@"+r.Version] {
			continue
		}
		seenNameVer[r.Name+"@"+r.Version] = true

		props := map[string]string{"forge:receipt": "true"}
		if r.Origin != "" {
			props["forge:origin"] = r.Origin
		}
		if r.ABI != "" {
			props["forge:abi"] = r.ABI
		}
		if r.Arch != "" {
			props["forge:arch"] = r.Arch
		}
		if r.MinGLIBC != "" {
			props["forge:min_glibc"] = r.MinGLIBC
		}
		compType := "library"
		if r.Name == "ezx" {
			compType = "application"
		}
		comp := domain.SBOMComponent{
			Ref:         ref,
			Type:        compType,
			Name:        r.Name,
			Version:     r.Version,
			PURL:        r.PURL,
			Scope:       "required",
			DownloadURL: r.SourceURL,
			Properties:  props,
		}
		if r.License != "" {
			comp.Licenses = []string{r.License}
		}
		if r.SHA256 != "" {
			comp.Hashes = []domain.SBOMHash{{Alg: "SHA-256", Content: r.SHA256}}
		}
		c.add("", comp)
	}

	var deps []domain.SBOMDependency
	for _, r := range recs {
		if len(r.Deps) == 0 {
			continue
		}
		parentRef := refByName[r.Name]
		var children []string
		for _, d := range r.Deps {
			if target, ok := refByNameVer[d]; ok {
				children = append(children, target)
			} else if name, _, ok := strings.Cut(d, "@"); ok {
				if target, ok := refByName[name]; ok {
					children = append(children, target)
				}
			} else if target, ok := refByName[d]; ok {
				children = append(children, target)
			}
		}
		if len(children) > 0 {
			deps = append(deps, domain.SBOMDependency{Ref: parentRef, DependsOn: children})
		}
	}
	return deps
}

func (c *collector) collect(stepName string, op domain.Operation, srcDir string) {
	if op.Packages != nil {
		buildPkgs, runtimePkgs := resolvePackages(op.Packages, c.vars, c.mgrID)
		for _, p := range runtimePkgs {
			c.add(stepName, packageComponent(stepName, c.mgrID, p, "required"))
		}
		for _, p := range buildPkgs {
			c.add(stepName, packageComponent(stepName, c.mgrID, p, "excluded"))
		}
	}
	if op.SourceInstall != nil {
		c.add(stepName, sourceComponent(stepName, op.SourceInstall, c.lookup, srcDir))
		for _, sub := range op.SourceInstall.Before {
			c.collect(stepName, sub, srcDir)
		}
		for _, sub := range op.SourceInstall.After {
			c.collect(stepName, sub, srcDir)
		}
	}
	if op.BinaryInstall != nil {
		c.add(stepName, binaryComponent(stepName, op.BinaryInstall, c.lookup))
	}
}

func packageComponent(stepName, mgrID, pkg, scope string) domain.SBOMComponent {
	comp := domain.SBOMComponent{
		Ref:        fmt.Sprintf("pkg:%s:%s:%s", scope, mgrID, pkg),
		Type:       "library",
		Name:       pkg,
		Scope:      scope,
		Properties: map[string]string{"forge:step": stepName, "forge:op": "packages"},
	}
	if info, ok := packaging.Inspect(mgrID, pkg); ok {
		comp.Version = info.Version
		if info.License != "" {
			comp.Licenses = []string{info.License}
		}
		comp.PURL = formatPkgPURL(info.PURLType, info.Distro, pkg, info.Version)
	} else {
		comp.PURL = formatPkgPURL(purlTypeForMgr(mgrID), defaultDistroForMgr(mgrID), pkg, "")
	}
	return comp
}

func sourceComponent(stepName string, src *domain.SourceInstall, lookup interpolation.Lookup, srcDir string) domain.SBOMComponent {
	rawURL := interpolation.Replace(src.URL, lookup)
	ver := interpolation.Replace(src.Version, lookup)
	if ver == "" && src.Ref != "" {
		ver = interpolation.Replace(src.Ref, lookup)
	}
	if ver == "" {
		ver = inferVersionFromURL(rawURL)
	}
	lic := interpolation.Replace(src.License, lookup)
	if lic == "" && srcDir != "" {
		lic = detectSourceLicense(srcDir)
	}
	comp := domain.SBOMComponent{
		Ref:        fmt.Sprintf("source:%s:%s", stepName, ver),
		Type:       "application",
		Name:       stepName,
		Version:    ver,
		PURL:       sourcePURL(stepName, rawURL, ver),
		Scope:      "required",
		Properties: map[string]string{"forge:step": stepName, "forge:op": "source_install"},
	}
	if lic != "" {
		comp.Licenses = []string{lic}
	}
	if src.Type == "git" {
		comp.VCSURL = rawURL
	} else {
		comp.DownloadURL = rawURL
	}
	if cs := interpolation.Replace(src.Checksum, lookup); cs != "" {
		digest := checksum.Normalize(cs)
		algo := src.ChecksumType
		if algo == "" {
			algo = checksum.InferAlgo(digest)
		}
		if cdxAlg := cdxHashAlg(algo); cdxAlg != "" && digest != "" {
			comp.Hashes = []domain.SBOMHash{{Alg: cdxAlg, Content: digest}}
		}
	}
	return comp
}

func binaryComponent(stepName string, bin *domain.BinaryInstall, lookup interpolation.Lookup) domain.SBOMComponent {
	rawURL := interpolation.Replace(bin.URL, lookup)
	ver := interpolation.Replace(bin.Version, lookup)
	if ver == "" {
		ver = inferVersionFromURL(rawURL)
	}
	comp := domain.SBOMComponent{
		Ref:         fmt.Sprintf("binary:%s:%s", stepName, ver),
		Type:        "application",
		Name:        stepName,
		Version:     ver,
		PURL:        sourcePURL(stepName, rawURL, ver),
		Scope:       "required",
		DownloadURL: rawURL,
		Properties:  map[string]string{"forge:step": stepName, "forge:op": "binary_install"},
	}
	if lic := interpolation.Replace(bin.License, lookup); lic != "" {
		comp.Licenses = []string{lic}
	}
	return comp
}

func resolvePackages(p *domain.PackagesOp, vars map[string]string, mgrID string) (build, runtime []string) {
	build = append(build, p.Build...)
	runtime = append(runtime, p.Runtime...)
	for _, c := range p.Conditional {
		if val, ok := vars[c.When.Var]; ok && evalCondition(c.When, val) {
			if c.Category == "build" {
				build = append(build, c.Packages...)
			} else {
				runtime = append(runtime, c.Packages...)
			}
		}
	}
	if mgrID != "" {
		build = packaging.ResolveNames(mgrID, build)
		runtime = packaging.ResolveNames(mgrID, runtime)
	}
	return build, runtime
}

func detectManagerID(override string) string {
	mgr, err := packaging.Detect(override)
	if err != nil || mgr == nil {
		return ""
	}
	return mgr.ID()
}

func formatPkgPURL(purlType, distro, pkg, ver string) string {
	if purlType == "" {
		purlType = "generic"
	}
	base := "pkg:" + purlType + "/"
	if distro != "" && purlType != "generic" {
		base += distro + "/"
	}
	base += url.PathEscape(pkg)
	if ver != "" {
		base += "@" + url.QueryEscape(ver)
	}
	return base
}

func sourcePURL(name, rawURL, ver string) string {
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

func detectSourceLicense(dir string) string {
	for _, name := range []string{"LICENSE", "LICENSE.txt", "LICENSE.md", "COPYING", "COPYRIGHT", "COPYRIGHT.txt"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if id := matchLicenseText(string(data)); id != "" {
			return id
		}
	}
	return ""
}

func matchLicenseText(text string) string {
	low := strings.ToLower(text)
	switch {
	case strings.Contains(low, "apache license") && strings.Contains(low, "version 2.0"):
		return "Apache-2.0"
	case strings.Contains(low, "postgresql license") || strings.Contains(low, "postgresql global development group"):
		return "PostgreSQL"
	case strings.Contains(low, "permission is hereby granted, free of charge"):
		return "MIT"
	case (strings.Contains(low, "permission to use, copy, modify, and/or distribute this software") || strings.Contains(low, "permission to use, copy, modify, and distribute this software")) && strings.Contains(low, "without fee"):
		return "ISC"
	case strings.Contains(low, "gnu general public license") && strings.Contains(low, "version 3"):
		return "GPL-3.0-or-later"
	case strings.Contains(low, "gnu general public license") && strings.Contains(low, "version 2"):
		return "GPL-2.0-or-later"
	case strings.Contains(low, "gnu lesser general public license") && strings.Contains(low, "version 3"):
		return "LGPL-3.0-or-later"
	case strings.Contains(low, "gnu lesser general public license") && strings.Contains(low, "version 2.1"):
		return "LGPL-2.1-or-later"
	case strings.Contains(low, "mozilla public license") && strings.Contains(low, "2.0"):
		return "MPL-2.0"
	case strings.Contains(low, "neither the name of") && strings.Contains(low, "redistributions in binary form"):
		return "BSD-3-Clause"
	case strings.Contains(low, "redistributions in binary form must reproduce"):
		return "BSD-2-Clause"
	default:
		return ""
	}
}

func cdxHashAlg(algo string) string {
	switch strings.ToLower(algo) {
	case "sha256":
		return "SHA-256"
	case "md5":
		return "MD5"
	default:
		return ""
	}
}

func purlTypeForMgr(mgr string) string {
	switch mgr {
	case "apt":
		return "deb"
	case "apk":
		return "apk"
	case "dnf", "yum":
		return "rpm"
	default:
		return "generic"
	}
}

func defaultDistroForMgr(mgr string) string {
	switch mgr {
	case "apt":
		return "debian"
	case "apk":
		return "alpine"
	case "dnf", "yum":
		return "redhat"
	default:
		return ""
	}
}

func evalCondition(c domain.VersionCondition, val string) bool {
	switch {
	case c.Gte != "":
		return version.Compare(val, c.Gte) >= 0
	case c.Lte != "":
		return version.Compare(val, c.Lte) <= 0
	case c.Gt != "":
		return version.Compare(val, c.Gt) > 0
	case c.Lt != "":
		return version.Compare(val, c.Lt) < 0
	case c.Eq != "":
		return version.Compare(val, c.Eq) == 0
	}
	return false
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
