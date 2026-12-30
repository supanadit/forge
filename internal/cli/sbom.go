package cli

import (
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/supanadit/forge/domain"
)

// SBOMService is the delivery's contract with the sbom use case.
//
//go:generate mockery --name SBOMService
type SBOMService interface {
	Generate(ctx context.Context, manifestPath string, opts domain.SBOMOptions) (domain.SBOMDocument, error)
}

// SBOMHandler is the terminal handler for `forge sbom`.
type SBOMHandler struct {
	svc SBOMService
}

// NewSBOMHandler constructs the handler and registers the sbom subcommand.
func NewSBOMHandler(root *cobra.Command, svc SBOMService) {
	h := &SBOMHandler{svc: svc}
	root.AddCommand(h.sbomCmd())
}

func (h *SBOMHandler) sbomCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "sbom <manifest.toml>",
		Short: "Generate a CycloneDX 1.5 JSON SBOM from a forge manifest",
		Args:  cobra.ExactArgs(1),
		RunE:  h.run,
	}
	cmd.Flags().StringP("output", "o", "-", "Output file path ('-' for stdout)")
	cmd.Flags().StringArray("var", nil, "Override manifest var (KEY=VALUE)")
	cmd.Flags().String("pkg-manager", "", "Override OS package manager detection (apt, dnf, yum, apk)")
	return cmd
}

func (h *SBOMHandler) run(cmd *cobra.Command, args []string) error {
	output, _ := cmd.Flags().GetString("output")
	varOverrides, _ := cmd.Flags().GetStringArray("var")
	pkgManager, _ := cmd.Flags().GetString("pkg-manager")

	doc, err := h.svc.Generate(cmd.Context(), args[0], domain.SBOMOptions{
		OutputPath:   output,
		VarOverrides: varOverrides,
		PkgManager:   pkgManager,
	})
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "❌ %v\n", err)
		return err
	}
	if output != "-" {
		fmt.Fprintf(cmd.OutOrStdout(), "📄 Wrote CycloneDX 1.5 SBOM (%d components) to %s\n", len(doc.Components), output)
	}
	return nil
}
