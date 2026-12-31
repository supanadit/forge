// Package cli is the terminal delivery layer for forge.
package cli

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/supanadit/forge/domain"
)

// BuildService is the delivery's contract with the build use case.
//
//go:generate mockery --name BuildService
type BuildService interface {
	Build(ctx context.Context, manifestPath string, opts domain.BuildOptions) (domain.BuildResult, error)
}

// BuildHandler is the terminal handler for `forge build`.
type BuildHandler struct {
	svc BuildService
}

// NewBuildHandler constructs the handler and registers the build subcommand.
func NewBuildHandler(root *cobra.Command, svc BuildService) {
	h := &BuildHandler{svc: svc}
	root.AddCommand(h.buildCmd())
}

func (h *BuildHandler) buildCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "build <manifest.toml>",
		Short: "Build a project from a forge manifest",
		Args:  cobra.ExactArgs(1),
		RunE:  h.run,
	}
	cmd.Flags().Int("parallel", 0, "Max parallel steps (0 = auto)")
	cmd.Flags().Bool("dry-run", false, "Print execution plan without running")
	cmd.Flags().Bool("fail-fast", true, "Stop on first step failure")
	cmd.Flags().BoolP("verbose", "v", false, "Stream live step output")
	cmd.Flags().StringArray("var", nil, "Override manifest var (KEY=VALUE)")
	cmd.Flags().String("cache-dir", "", "Override build cache directory")
	cmd.Flags().Bool("no-cache", false, "Disable the build cache and run all steps")
	cmd.Flags().String("pkg-manager", "", "Override OS package manager detection (apt, dnf, yum, apk)")
	cmd.Flags().String("sbom", "", "Write a CycloneDX 1.5 JSON SBOM to path (or '-' for stdout)")
	cmd.Flags().Bool("slim", false, "Slim image after build (clear fetch cache, strip ELF debug symbols, prune docs/static libs)")
	cmd.Flags().String("destdir", "", "Stage installations under DESTDIR instead of root")
	return cmd
}

func (h *BuildHandler) run(cmd *cobra.Command, args []string) error {
	manifestPath := args[0]
	parallel, _ := cmd.Flags().GetInt("parallel")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	failFast, _ := cmd.Flags().GetBool("fail-fast")
	verbose, _ := cmd.Flags().GetBool("verbose")
	varOverrides, _ := cmd.Flags().GetStringArray("var")
	cacheDir, _ := cmd.Flags().GetString("cache-dir")
	noCache, _ := cmd.Flags().GetBool("no-cache")
	pkgManager, _ := cmd.Flags().GetString("pkg-manager")
	sbomPath, _ := cmd.Flags().GetString("sbom")
	slim, _ := cmd.Flags().GetBool("slim")
	destDir, _ := cmd.Flags().GetString("destdir")

	opts := domain.BuildOptions{
		Parallel:     parallel,
		DryRun:       dryRun,
		FailFast:     failFast,
		Verbose:      verbose,
		VarOverrides: varOverrides,
		CacheDir:     cacheDir,
		NoCache:      noCache,
		PkgManager:   pkgManager,
		SBOMPath:     sbomPath,
		Slim:         slim,
		DestDir:      destDir,
	}

	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "🔨 Building %s\n", manifestPath)

	res, err := h.svc.Build(cmd.Context(), manifestPath, opts)
	printBuildResult(out, res, err != nil)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "\n❌ Build failed: %v\n", err)
		return err
	}
	return nil
}

func printBuildResult(out io.Writer, res domain.BuildResult, failedBuild bool) {
	var failed []domain.StepResult
	for _, sr := range res.Steps {
		switch sr.Status {
		case domain.StepStatusSuccess:
			fmt.Fprintf(out, "  ✓ %s (%v)\n", sr.Name, sr.Duration.Round(time.Millisecond))
		case domain.StepStatusFailed:
			fmt.Fprintf(out, "  ✗ %s (%v)\n", sr.Name, sr.Duration.Round(time.Millisecond))
			failed = append(failed, sr)
		case domain.StepStatusSkipped:
			fmt.Fprintf(out, "  - %s skipped\n", sr.Name)
		case domain.StepStatusCached:
			fmt.Fprintf(out, "  ⚡ %s (cached)\n", sr.Name)
		default:
			fmt.Fprintf(out, "  ? %s (%v)\n", sr.Name, sr.Duration.Round(time.Millisecond))
		}
	}
	if !failedBuild && len(failed) == 0 {
		fmt.Fprintf(out, "✅ Build complete: %d steps in %v\n", len(res.Steps), res.TotalDuration.Round(time.Millisecond))
		return
	}
	if len(failed) > 0 {
		fmt.Fprintf(out, "\n❌ %d step(s) failed:\n", len(failed))
		for _, sr := range failed {
			fmt.Fprintf(out, "  %s (%v): %v\n", sr.Name, sr.Duration.Round(time.Millisecond), sr.Err)
		}
	}
}
