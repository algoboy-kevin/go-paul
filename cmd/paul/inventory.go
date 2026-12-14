package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/algoboy-kevin/go-paul/internal/registry"
	"github.com/algoboy-kevin/go-paul/internal/report"
)

// inventoryOptions is everything one `paul inventory` run reads from the command
// line.
type inventoryOptions struct {
	registryPath string
	json         bool
	byStore      bool
}

func newInventoryCommand() *cobra.Command {
	opts := inventoryOptions{}
	cmd := &cobra.Command{
		Use:   "inventory",
		Short: "print the machine-readable catalog, or per-store coverage",
		Long: `Print the registry as a catalog: every row into a machine-readable form, and
optionally how much of each store paul could actually verify.

--json writes one stable, versioned object — every row with the generated and
authored fields the registry declares on it, and no field the registry does not
declare — so a notebook reads the contract instead of parsing Markdown (R6.3).

--by-store adds, per store, how many data points are verified, declared and
missing (R9.3). A store whose data points are all declared is listed with a zero in
verified rather than left out: "nobody looked" is the answer the reader came for,
and omitting it is how a catalog makes an unverified store look watched.`,
		Args: noArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runInventory(cmd.OutOrStdout(), opts)
		},
	}

	flags := cmd.Flags()
	flags.StringVar(&opts.registryPath, "registry", filepath.Join(".paul", "registry.json"), "registry file to read")
	flags.BoolVar(&opts.json, "json", false, "write the catalog as one JSON document")
	flags.BoolVar(&opts.byStore, "by-store", false, "also report, per store, how many data points are verified, declared and missing")
	return cmd
}

func runInventory(out io.Writer, opts inventoryOptions) error {
	reg, err := registry.Load(opts.registryPath)
	switch {
	case err == nil:
	case errors.Is(err, fs.ErrNotExist):
		return asUsageError(fmt.Errorf("inventory: %s does not exist: run paul gen first, then author the rows it discovers", opts.registryPath))
	default:
		return asUsageError(fmt.Errorf("inventory: %w", err))
	}

	if opts.json {
		data, err := report.CatalogJSON(reg, opts.byStore)
		if err != nil {
			return fmt.Errorf("inventory: %w", err)
		}
		if _, err := out.Write(data); err != nil {
			return fmt.Errorf("inventory: write the catalog: %w", err)
		}
		return nil
	}

	if _, err := io.WriteString(out, report.InventoryText(reg, opts.byStore)); err != nil {
		return fmt.Errorf("inventory: write the catalog: %w", err)
	}
	return nil
}
