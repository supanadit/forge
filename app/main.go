// Package main is forge's composition root. It wires concrete drivers into
// use-case modules and the terminal delivery layer via fx.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"go.uber.org/fx"

	"github.com/supanadit/forge/build"
	"github.com/supanadit/forge/cache"
	"github.com/supanadit/forge/compat"
	"github.com/supanadit/forge/compile"
	"github.com/supanadit/forge/fetch"
	"github.com/supanadit/forge/internal/cli"
	"github.com/supanadit/forge/internal/cli/args"
	"github.com/supanadit/forge/internal/repository/disk"
	"github.com/supanadit/forge/internal/repository/oci"
	"github.com/supanadit/forge/internal/repository/posix"
	"github.com/supanadit/forge/manifest"
	"github.com/supanadit/forge/operation"
	"github.com/supanadit/forge/pack"
	"github.com/supanadit/forge/packages"
	"github.com/supanadit/forge/pkg/packaging"
	"github.com/supanadit/forge/sbom"
	"github.com/supanadit/forge/step"
	"github.com/supanadit/forge/validate"
)

func defaultCacheDir() (string, error) {
	if d := os.Getenv("FORGE_CACHE_DIR"); d != "" {
		return d, nil
	}
	if x := os.Getenv("XDG_CACHE_HOME"); x != "" {
		return filepath.Join(x, "forge"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "forge"), nil
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	rootCmd := args.NewRootCmd()
	rootCmd.SetContext(ctx)

	cacheDir, err := defaultCacheDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	app := fx.New(
		fx.NopLogger,
		fx.Supply(rootCmd),
		fx.Provide(
			fx.Annotate(disk.NewManifestRepository, fx.As(new(manifest.ManifestRepository))),
			fx.Annotate(disk.NewFetchRepository, fx.As(new(fetch.FetchRepository))),
			fx.Annotate(disk.NewCompileRepository, fx.As(new(compile.CompileRepository))),
			disk.NewSBOMRepository,
			fx.Annotate(disk.NewABIRepository, fx.As(new(compat.ABIProfileReader))),
			fx.Annotate(func(r *disk.SBOMRepository) sbom.SBOMWriter { return r }),
			fx.Annotate(func(r *disk.SBOMRepository) sbom.ReceiptReader { return r }),
			fx.Annotate(func(r *disk.SBOMRepository) compat.InstalledReceiptReader { return r }),
			fx.Annotate(disk.NewPackRepository, fx.As(new(pack.PackWriter))),
			fx.Annotate(oci.NewPackagesRepository, fx.As(new(packages.OCIInstaller))),
			fx.Annotate(posix.NewOperationRunner, fx.As(new(operation.Runtime))),
			fx.Annotate(packaging.NewChecker, fx.As(new(cache.PackageChecker))),
			fx.Annotate(func() (cache.CacheStore, error) { return disk.NewCacheStore(cacheDir) }),

			manifest.NewService,
			fetch.NewService,
			compile.NewService,
			packages.NewService,

			fx.Annotate(func(s *packages.Service) operation.PackageInstaller { return s }),
			fx.Annotate(func(s *fetch.Service) operation.SourceFetcher { return s }),
			fx.Annotate(func(s *compile.Service) operation.SourceCompiler { return s }),
			operation.NewService,

			fx.Annotate(func(s *operation.Service) step.Operations { return s }),
			fx.Annotate(func(s *packages.Service) step.Cleaner { return s }),
			fx.Annotate(func(s *fetch.Service) step.FetchCleaner { return s }),
			step.NewService,

			cache.NewService,
			fx.Annotate(func(inner *step.Service, svc *cache.Service) build.StepExecutor {
				return cache.NewCachedExecutor(inner, svc)
			}),
			fx.Annotate(func(s *manifest.Service) build.ManifestSource { return s }),
			fx.Annotate(func(s *manifest.Service) validate.ManifestReader { return s }),
			fx.Annotate(func(s *manifest.Service) sbom.SBOMManifestReader { return s }),
			fx.Annotate(func(s *manifest.Service) pack.PackManifestReader { return s }),
			sbom.NewService,
			fx.Annotate(func(s *sbom.Service) build.SBOMGenerator { return s }),
			fx.Annotate(func(s *sbom.Service) cli.SBOMService { return s }),
			build.NewService,
			fx.Annotate(func(s *build.Service) cli.BuildService { return s }),
			fx.Annotate(func(s *build.Service) pack.PackBuilder { return s }),
			fx.Annotate(pack.NewService, fx.As(new(cli.PackService))),
			fx.Annotate(compat.NewService, fx.As(new(cli.CompatService))),
			fx.Annotate(validate.NewService, fx.As(new(cli.ValidateService))),
			fx.Annotate(func(svc *cache.Service) cli.CacheCleaner { return svc }),
		),
		fx.Invoke(
			func(p *packages.Service, i packages.OCIInstaller) { p.SetOCIInstaller(i) },
			args.RegisterRootCmd,
			args.RegisterInitCmd,
			cli.NewBuildHandler,
			cli.NewValidateHandler,
			cli.NewCacheHandler,
			cli.NewSBOMHandler,
			cli.NewPackHandler,
			cli.NewCompatHandler,
		),
	)

	if err := app.Start(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(args.ExitCode(err))
	}
	if err := app.Stop(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
