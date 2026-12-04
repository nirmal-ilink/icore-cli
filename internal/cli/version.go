package cli

import (
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/buildinfo"
)

func newVersionCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the icore version",
		Long:  "Print the version, commit and build date of this icore binary.",
		Example: `  icore version
  icore version --json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			info := buildinfo.Get()
			if app.JSON {
				enc := json.NewEncoder(app.Stdout)
				enc.SetIndent("", "  ")
				return enc.Encode(info)
			}
			fmt.Fprintf(app.Stdout, "icore %s\n", info.Version)
			if info.Commit != "" {
				fmt.Fprintf(app.Stdout, "commit:  %s\n", info.Commit)
			}
			if info.BuildDate != "" {
				fmt.Fprintf(app.Stdout, "built:   %s\n", info.BuildDate)
			}
			fmt.Fprintf(app.Stdout, "go:      %s %s/%s\n", info.GoVersion, info.OS, info.Arch)
			return nil
		},
	}
}
