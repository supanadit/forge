package cli

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/supanadit/forge/domain"
)

// CompatService is the delivery's contract with the compat use case.
//
//go:generate mockery --name CompatService
type CompatService interface {
	Verify(ctx context.Context, req domain.VerifyRequest) (domain.CompatReport, error)
}

// CompatHandler is the terminal handler for `forge verify`.
type CompatHandler struct {
	svc CompatService
}

// NewCompatHandler constructs the handler and registers the verify subcommand.
func NewCompatHandler(root *cobra.Command, svc CompatService) {
	h := &CompatHandler{svc: svc}
	root.AddCommand(h.verifyCmd())
}

func (h *CompatHandler) verifyCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "verify",
		Short: "Verify installed package receipts against a target ABI profile (glibc, musl, static)",
		Args:  cobra.NoArgs,
		RunE:  h.run,
	}
	cmd.Flags().String("root", "/", "Target rootfs directory containing var/lib/forge/installed/")
	cmd.Flags().String("abi-file", "", "Path to target abi.json (defaults to <root>/var/lib/forge/abi.json)")
	cmd.Flags().String("compat", "strict", "Compatibility mode: strict (exact ABI) or compatible (same libc, older compat_abis allowed)")
	cmd.Flags().Bool("json", false, "Emit verification report as JSON")
	return cmd
}

type verifyIssueJSON struct {
	Kind      string `json:"kind"`
	Package   string `json:"package"`
	Binary    string `json:"binary,omitempty"`
	Required  string `json:"required"`
	Available string `json:"available"`
}

type verifyReportJSON struct {
	ABI     string            `json:"abi"`
	Libc    string            `json:"libc"`
	Checked int               `json:"checked"`
	OK      bool              `json:"ok"`
	Issues  []verifyIssueJSON `json:"issues,omitempty"`
}

func (h *CompatHandler) run(cmd *cobra.Command, _ []string) error {
	root, _ := cmd.Flags().GetString("root")
	abiFile, _ := cmd.Flags().GetString("abi-file")
	compatMode, _ := cmd.Flags().GetString("compat")
	asJSON, _ := cmd.Flags().GetBool("json")

	rep, err := h.svc.Verify(cmd.Context(), domain.VerifyRequest{
		Root:    root,
		ABIFile: abiFile,
		Compat:  compatMode,
	})
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "❌ %v\n", err)
		return err
	}

	if asJSON {
		out := verifyReportJSON{
			ABI:     rep.Target.ABI,
			Libc:    rep.Target.Libc,
			Checked: rep.Checked,
			OK:      len(rep.Issues) == 0,
		}
		for _, iss := range rep.Issues {
			out.Issues = append(out.Issues, verifyIssueJSON{
				Kind: iss.Kind, Package: iss.Package, Binary: iss.Binary,
				Required: iss.Required, Available: iss.Available,
			})
		}
		data, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(cmd.OutOrStdout(), string(data))
	} else if len(rep.Issues) == 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "✅ Verified %d package(s) against %s (%s %s)\n", rep.Checked, rep.Target.ABI, rep.Target.Libc, rep.Target.LibcVersion)
	} else {
		fmt.Fprintf(cmd.ErrOrStderr(), "❌ Found %d ABI compatibility issue(s) against %s (%s %s):\n", len(rep.Issues), rep.Target.ABI, rep.Target.Libc, rep.Target.LibcVersion)
		for _, iss := range rep.Issues {
			loc := iss.Package
			if iss.Binary != "" {
				loc += " (" + iss.Binary + ")"
			}
			fmt.Fprintf(cmd.ErrOrStderr(), "  - %s: %s (required %s, available %s)\n", iss.Kind, loc, iss.Required, iss.Available)
		}
	}

	if len(rep.Issues) > 0 {
		return fmt.Errorf("%d ABI compatibility issue(s) detected", len(rep.Issues))
	}
	return nil
}
