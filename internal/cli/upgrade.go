package cli

import (
	"encoding/json"
	"fmt"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/buildinfo"
	"github.com/nirmal-ilink/icore-cli/internal/release"
)

type upgradeResult struct {
	From      string `json:"from"`
	To        string `json:"to"`
	Upgraded  bool   `json:"upgraded"`
	Path      string `json:"path"`
	Asset     string `json:"asset,omitempty"`
	Checksum  string `json:"checksum_verified,omitempty"`
	DryRun    bool   `json:"dry_run,omitempty"`
	Unchanged string `json:"reason,omitempty"`
}

func newUpgradeCmd(app *App) *cobra.Command {
	var version string
	var force, dryRun bool
	cmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Upgrade icore to the latest release",
		Long: `Download the latest (or a chosen) icore release, verify its SHA-256 checksum
against the release's checksums.txt, and replace this binary in place.

Installs made with Homebrew or npm must be upgraded with that tool instead;
icore tells you the right command.`,
		Example: `  icore upgrade
  icore upgrade --version v0.2.0
  icore upgrade --dry-run --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, err := release.Executable()
			if err != nil {
				return err
			}
			if m := release.DetectInstallMethod(exe); m != release.MethodScript {
				return &Error{Code: ExitUsage, Message: fmt.Sprintf("icore was installed with %s", m), Hint: "upgrade it with: " + release.UpgradeHint(m)}
			}
			client := release.NewClient()
			target := version
			if target == "" {
				target, err = client.Latest(cmd.Context())
				if err != nil {
					return &Error{Code: ExitNetwork, Message: err.Error(), Retryable: true}
				}
			} else if target, err = release.NormalizeVersion(target); err != nil {
				return Usagef("--version: %v", err)
			}
			current, err := release.NormalizeVersion(buildinfo.Version)
			if err != nil {
				current = buildinfo.Version // "dev"
			}
			res := upgradeResult{From: current, To: target, Path: exe, DryRun: dryRun}
			if current == target && !force {
				res.Unchanged = "already on this version"
				return printUpgrade(app, res)
			}
			if dryRun {
				res.Asset = release.AssetName(target, runtime.GOOS, runtime.GOARCH)
				return printUpgrade(app, res)
			}
			if !app.JSON {
				fmt.Fprintf(app.Stderr, "Downloading icore %s...\n", target)
			}
			archive, asset, err := client.Download(cmd.Context(), target, runtime.GOOS, runtime.GOARCH)
			res.Asset = asset
			if err != nil {
				return &Error{Code: ExitError, Message: err.Error(), Hint: "nothing was changed; the current binary is still installed"}
			}
			bin, err := release.ExtractBinary(archive, asset)
			if err != nil {
				return err
			}
			if err := release.ReplaceExecutable(exe, bin); err != nil {
				return err
			}
			res.Upgraded = true
			res.Checksum = "sha256"
			return printUpgrade(app, res)
		},
	}
	cmd.Flags().StringVar(&version, "version", "", "install this version instead of the latest (e.g. v0.2.0)")
	cmd.Flags().BoolVar(&force, "force", false, "reinstall even when already on that version")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be installed without changing anything")
	return cmd
}

func printUpgrade(app *App, r upgradeResult) error {
	if app.JSON {
		enc := json.NewEncoder(app.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	switch {
	case r.Unchanged != "":
		fmt.Fprintf(app.Stdout, "icore %s is already installed at %s\n", r.To, r.Path)
	case r.DryRun:
		fmt.Fprintf(app.Stdout, "Would upgrade %s -> %s using %s (dry run, nothing changed)\n", r.From, r.To, r.Asset)
	default:
		fmt.Fprintf(app.Stdout, "Upgraded icore %s -> %s (checksum verified) at %s\n", r.From, r.To, r.Path)
	}
	return nil
}
