package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Deprecation (docs/versioning.md). Cobra's own Deprecated fields print through the
// command's output writer, which is stdout here and would corrupt --json, so icore
// marks commands and flags with annotations and warns on stderr itself.

const deprecatedKey = "icore-deprecated"

// deprecateCommand marks cmd as deprecated; msg names the replacement.
func deprecateCommand(cmd *cobra.Command, msg string) {
	if cmd.Annotations == nil {
		cmd.Annotations = map[string]string{}
	}
	cmd.Annotations[deprecatedKey] = msg
}

// deprecateFlag marks a flag as deprecated; msg names the replacement.
func deprecateFlag(fs *pflag.FlagSet, name, msg string) {
	_ = fs.SetAnnotation(name, deprecatedKey, []string{msg})
}

// warnDeprecated prints one stderr line per deprecated command or flag used.
func warnDeprecated(w io.Writer, cmd *cobra.Command) {
	if msg := cmd.Annotations[deprecatedKey]; msg != "" {
		fmt.Fprintf(w, "warning: %q is deprecated and will be removed: %s\n", cmd.CommandPath(), msg)
	}
	cmd.Flags().Visit(func(f *pflag.Flag) {
		if a := f.Annotations[deprecatedKey]; len(a) > 0 {
			fmt.Fprintf(w, "warning: --%s is deprecated and will be removed: %s\n", f.Name, a[0])
		}
	})
}
