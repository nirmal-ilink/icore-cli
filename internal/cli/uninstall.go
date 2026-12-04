package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/core/paths"
	"github.com/nirmal-ilink/icore-cli/internal/release"
)

type uninstallResult struct {
	Removed    []string `json:"removed"`
	Kept       []string `json:"kept,omitempty"`
	BinaryHint string   `json:"binary_hint,omitempty"`
}

func newUninstallCmd(app *App) *cobra.Command {
	var keepConfig bool
	cmd := &cobra.Command{
		Use:   "uninstall",
		Short: "Remove icore, its configuration and its saved state",
		Long: `Remove the icore binary (when it was installed with the install script or a
direct download), its configuration directory and its state directory.

Homebrew and npm installs keep their binary; icore prints the command that
removes it. Use --keep-config to keep your profiles for a later reinstall.`,
		Example: `  icore uninstall
  icore uninstall --keep-config
  icore uninstall --yes --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			exe, err := release.Executable()
			if err != nil {
				return err
			}
			method := release.DetectInstallMethod(exe)
			configDir, err := paths.ConfigDir()
			if err != nil {
				return err
			}
			stateDir, err := paths.StateDir()
			if err != nil {
				return err
			}

			var plan []string
			if !keepConfig {
				plan = append(plan, configDir)
			}
			plan = append(plan, stateDir)
			if method == release.MethodScript {
				plan = append(plan, exe)
			}
			if !app.JSON {
				fmt.Fprintln(app.Stderr, "This removes:")
				for _, p := range plan {
					fmt.Fprintf(app.Stderr, "  %s\n", p)
				}
			}
			if err := app.Confirm("Uninstall icore?"); err != nil {
				return err
			}

			res := uninstallResult{Removed: []string{}}
			for _, dir := range []string{configDir, stateDir} {
				if dir == configDir && keepConfig {
					res.Kept = append(res.Kept, dir)
					continue
				}
				if _, err := os.Stat(dir); err != nil {
					continue
				}
				if err := os.RemoveAll(dir); err != nil {
					return fmt.Errorf("removing %s: %w", dir, err)
				}
				res.Removed = append(res.Removed, dir)
			}
			if method == release.MethodScript {
				removed, err := removeBinary(exe)
				if err != nil {
					return err
				}
				res.Removed = append(res.Removed, removed...)
			} else {
				res.BinaryHint = uninstallHint(method)
			}

			if app.JSON {
				enc := json.NewEncoder(app.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(res)
			}
			for _, p := range res.Removed {
				fmt.Fprintf(app.Stdout, "removed %s\n", p)
			}
			if res.BinaryHint != "" {
				fmt.Fprintf(app.Stdout, "To remove the binary, run: %s\n", res.BinaryHint)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&keepConfig, "keep-config", false, "keep the configuration directory (profiles)")
	return cmd
}

func uninstallHint(m release.InstallMethod) string {
	switch m {
	case release.MethodHomebrew:
		return "brew uninstall icore"
	case release.MethodNPM:
		return "npm uninstall -g " + release.NPMPackage
	}
	return ""
}

// installDirIsOurs reports whether dir holds nothing but icore files, so it is safe to delete.
func installDirIsOurs(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		switch filepath.Base(e.Name()) {
		case "icore", "icore.exe", "icore.exe.old":
		default:
			return false
		}
	}
	return true
}
