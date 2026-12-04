package cli

import (
	"fmt"
	"io"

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
			return app.print(info, func(w io.Writer) {
				fmt.Fprintf(w, "icore %s\n", info.Version)
				if info.Commit != "" {
					fmt.Fprintf(w, "commit:  %s\n", info.Commit)
				}
				if info.BuildDate != "" {
					fmt.Fprintf(w, "built:   %s\n", info.BuildDate)
				}
				fmt.Fprintf(w, "go:      %s %s/%s\n", info.GoVersion, info.OS, info.Arch)
			})
		},
	}
}
