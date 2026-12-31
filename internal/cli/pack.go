package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/supanadit/forge/domain"
)

// PackService is the delivery's contract with the pack use case.
//
//go:generate mockery --name PackService
type PackService interface {
	Pack(ctx context.Context, manifestPath string, opts domain.PackOptions) (domain.PackResult, error)
}

// PackHandler is the terminal handler for `forge pack`.
type PackHandler struct {
	svc PackService
}

// NewPackHandler constructs the handler and registers the pack subcommand.
func NewPackHandler(root *cobra.Command, svc PackService) {
	h := &PackHandler{svc: svc}
	root.AddCommand(h.packCmd())
}

func (h *PackHandler) packCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pack <manifest.toml>",
		Short: "Build a manifest into split runtime/-dev package trees with receipts",
		Args:  cobra.ExactArgs(1),
		RunE:  h.run,
	}
	cmd.Flags().StringP("out", "o", "", "Output directory for runtime/ and dev/ trees (required)")
	_ = cmd.MarkFlagRequired("out")
	cmd.Flags().String("version", "", "Override package version in receipt")
	cmd.Flags().String("arch", "", "Override target architecture (defaults to ARCH var or GOARCH)")
	cmd.Flags().String("abi", "", "Override ABI epoch (defaults to FORGE_ABI or v1)")
	cmd.Flags().String("license", "", "Override SPDX license identifier")
	cmd.Flags().StringArray("dep", nil, "Runtime dependency (repeatable, e.g. --dep openssl@3.0.22)")
	cmd.Flags().Bool("no-dev", false, "Do not split -dev files into a separate dev/ tree")
	cmd.Flags().Int("parallel", 0, "Max parallel steps (0 = auto)")
	cmd.Flags().BoolP("verbose", "v", false, "Stream live step output")
	cmd.Flags().StringArray("var", nil, "Override manifest var (KEY=VALUE)")
	cmd.Flags().String("cache-dir", "", "Override build cache directory")
	cmd.Flags().Bool("no-cache", false, "Disable the build cache and run all steps")
	cmd.Flags().String("pkg-manager", "", "Override OS package manager detection (apt, dnf, yum, apk)")
	return cmd
}

func (h *PackHandler) run(cmd *cobra.Command, args []string) error {
	outDir, _ := cmd.Flags().GetString("out")
	ver, _ := cmd.Flags().GetString("version")
	arch, _ := cmd.Flags().GetString("arch")
	abi, _ := cmd.Flags().GetString("abi")
	lic, _ := cmd.Flags().GetString("license")
	deps, _ := cmd.Flags().GetStringArray("dep")
	noDev, _ := cmd.Flags().GetBool("no-dev")
	parallel, _ := cmd.Flags().GetInt("parallel")
	verbose, _ := cmd.Flags().GetBool("verbose")
	varOverrides, _ := cmd.Flags().GetStringArray("var")
	cacheDir, _ := cmd.Flags().GetString("cache-dir")
	noCache, _ := cmd.Flags().GetBool("no-cache")
	pkgManager, _ := cmd.Flags().GetString("pkg-manager")

	opts := domain.PackOptions{
		OutDir:       outDir,
		Version:      ver,
		Arch:         arch,
		ABI:          abi,
		License:      lic,
		Deps:         deps,
		NoDev:        noDev,
		Parallel:     parallel,
		Verbose:      verbose,
		VarOverrides: varOverrides,
		CacheDir:     cacheDir,
		NoCache:      noCache,
		PkgManager:   pkgManager,
	}

	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "📦 Packing %s -> %s\n", args[0], outDir)

	res, err := h.svc.Pack(cmd.Context(), args[0], opts)
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "\n❌ Pack failed: %v\n", err)
		return err
	}
	fmt.Fprintf(out, "✅ Packed %s@%s: %d runtime files", res.Name, res.Version, len(res.RuntimeReceipt.Files))
	if res.DevReceipt != nil {
		fmt.Fprintf(out, ", %d dev files", len(res.DevReceipt.Files))
	}
	if res.RuntimeReceipt.MinGLIBC != "" {
		fmt.Fprintf(out, " (min glibc %s)", res.RuntimeReceipt.MinGLIBC)
	}
	fmt.Fprintln(out)
	return nil
}
