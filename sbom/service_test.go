package sbom

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/supanadit/forge/domain"
)

type stubReader struct{ m domain.Manifest }

func (s stubReader) Load(context.Context, string) (domain.Manifest, error) { return s.m, nil }

type recordingWriter struct {
	path string
	doc  domain.SBOMDocument
}

func (w *recordingWriter) Write(path string, doc domain.SBOMDocument) error {
	w.path = path
	w.doc = doc
	return nil
}

func TestGenerate_PackagesSourceAndBinaryWithAutoLicense(t *testing.T) {
	srcDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "COPYRIGHT"), []byte("PostgreSQL License\nCopyright PostgreSQL Global Development Group"), 0o644))

	m := domain.Manifest{
		Project: domain.Project{Name: "postgres-image", Description: "Postgres container"},
		Vars:    map[string]string{"PG_VER": "17.2"},
		Steps: []domain.Step{
			{
				Name: "base",
				Ops: []domain.Operation{{Packages: &domain.PackagesOp{
					Build:   []string{"bison"},
					Runtime: []string{"curl"},
				}}},
			},
			{
				Name:      "postgresql",
				DependsOn: []string{"base"},
				Ops: []domain.Operation{{SourceInstall: &domain.SourceInstall{
					Type:     "archive",
					URL:      "https://ftp.postgresql.org/pub/source/v${PG_VER}/postgresql-${PG_VER}.tar.gz",
					Checksum: "a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0c1d2e3f4a5b6c7d8e9f0a1b2",
				}}},
			},
			{
				Name: "pgmetrics",
				Ops: []domain.Operation{{BinaryInstall: &domain.BinaryInstall{
					URL:     "https://github.com/rapidloop/pgmetrics/releases/download/v1.16.0/pgmetrics_1.16.0_linux_amd64.tar.gz",
					License: "Apache-2.0",
				}}},
			},
		},
	}

	writer := &recordingWriter{}
	svc := NewService(stubReader{m: m}, writer, nil)
	doc, err := svc.GenerateFromManifest(context.Background(), domain.SBOMInput{
		Manifest:   m,
		Vars:       m.Vars,
		SourceDirs: map[string]string{"postgresql": srcDir},
		Options:    domain.SBOMOptions{OutputPath: "sbom.cdx.json", PkgManager: "apt"},
	})
	require.NoError(t, err)
	assert.Equal(t, "sbom.cdx.json", writer.path)
	assert.Len(t, doc.Components, 4)

	byName := map[string]domain.SBOMComponent{}
	for _, c := range doc.Components {
		byName[c.Name] = c
	}
	assert.Equal(t, "required", byName["curl"].Scope)
	assert.Equal(t, "excluded", byName["bison"].Scope)
	assert.Equal(t, "17.2", byName["postgresql"].Version)
	assert.Equal(t, []string{"PostgreSQL"}, byName["postgresql"].Licenses)
	require.Len(t, byName["postgresql"].Hashes, 1)
	assert.Equal(t, "SHA-256", byName["postgresql"].Hashes[0].Alg)
	assert.Equal(t, []string{"Apache-2.0"}, byName["pgmetrics"].Licenses)
	assert.Contains(t, byName["pgmetrics"].PURL, "pkg:github/rapidloop/pgmetrics@1.16.0")
}

func TestMatchLicenseText_ISCAndToolVersion(t *testing.T) {
	assert.Equal(t, "ISC", matchLicenseText("Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted"))
	assert.Equal(t, "ISC", matchLicenseText("Permission to use, copy, modify, and distribute this software for any purpose with or without fee is hereby granted"))

	orig := ToolVersion
	ToolVersion = "1.1.1"
	t.Cleanup(func() { ToolVersion = orig })

	m := domain.Manifest{Project: domain.Project{Name: "demo"}}
	svc := NewService(stubReader{m: m}, &recordingWriter{}, nil)
	doc, err := svc.GenerateFromManifest(context.Background(), domain.SBOMInput{
		Manifest: m,
		Vars:     map[string]string{},
		Options:  domain.SBOMOptions{},
	})
	require.NoError(t, err)
	assert.Equal(t, "1.1.1", doc.ToolVersion)
}

type stubReceiptReader struct{ recs []domain.PackageReceipt }

func (s stubReceiptReader) ReadReceipts(string) ([]domain.PackageReceipt, error) {
	return s.recs, nil
}

func TestGenerate_FromReceiptsOnlyWithDependencies(t *testing.T) {
	rr := stubReceiptReader{
		recs: []domain.PackageReceipt{
			{
				Name:     "openssl",
				Version:  "3.0.22",
				Arch:     "amd64",
				ABI:      "v1",
				License:  "Apache-2.0",
				Origin:   "forge-source",
				PURL:     "pkg:github/openssl/openssl@3.0.22",
				MinGLIBC: "2.34",
			},
			{
				Name:     "libevent",
				Version:  "2.1.12",
				Arch:     "amd64",
				ABI:      "v1",
				License:  "BSD-3-Clause",
				Origin:   "forge-source",
				PURL:     "pkg:github/libevent/libevent@2.1.12",
				Deps:     []string{"openssl@3.0.22"},
				MinGLIBC: "2.36",
			},
		},
	}

	writer := &recordingWriter{}
	svc := NewService(nil, writer, rr)
	doc, err := svc.Generate(context.Background(), "", domain.SBOMOptions{
		OutputPath: "sbom.cdx.json",
		ReceiptDir: "/var/lib/forge/installed",
	})
	require.NoError(t, err)
	require.Len(t, doc.Components, 2)

	byName := map[string]domain.SBOMComponent{}
	for _, c := range doc.Components {
		byName[c.Name] = c
	}
	assert.Equal(t, "3.0.22", byName["openssl"].Version)
	assert.Equal(t, "2.34", byName["openssl"].Properties["forge:min_glibc"])
	assert.Equal(t, []string{"BSD-3-Clause"}, byName["libevent"].Licenses)

	var libeventDeps []string
	for _, d := range doc.Dependencies {
		if d.Ref == "forge:pkg:libevent@2.1.12" {
			libeventDeps = d.DependsOn
		}
	}
	assert.Equal(t, []string{"forge:pkg:openssl@3.0.22"}, libeventDeps)
}
