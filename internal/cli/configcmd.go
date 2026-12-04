package cli

import (
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/core/config"
)

func newConfigCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Read and change icore settings",
		Long: `Read and change settings in the user config file. Profile settings apply to
the selected profile (--profile, ICORE_PROFILE, or default_profile).

Effective values follow this precedence, strongest first:
  flags > ICORE_* environment variables > .icore.toml (project) > user config > defaults

Settings:
` + keyHelp(),
		Example: `  icore config list
  icore config get app_url
  icore config set output json
  icore config set domains healthcare,bfsi --profile staging
  icore config unset ca_cert`,
	}
	cmd.AddCommand(newConfigGetCmd(app), newConfigSetCmd(app), newConfigListCmd(app), newConfigUnsetCmd(app))
	return cmd
}

func keyHelp() string {
	s := ""
	for _, k := range config.Keys {
		s += fmt.Sprintf("  %-16s %s (%s)\n", k.Name, k.Description, k.Scope)
	}
	return s
}

type configValue struct {
	Profile string `json:"profile,omitempty"`
	Key     string `json:"key"`
	Value   string `json:"value"`
	Source  string `json:"source"`
}

func newConfigGetCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "get <key>",
		Short: "Print the effective value of a setting",
		Long:  "Print the value icore will use for a setting, after applying flags, environment, project file, user config and defaults. --json also says where it came from.",
		Example: `  icore config get app_url
  icore config get output --json`,
		Args:      cobra.ExactArgs(1),
		ValidArgs: keyNames(),
		RunE: func(cmd *cobra.Command, args []string) error {
			key := args[0]
			k, ok := config.LookupKey(key)
			if !ok {
				return Usagef("unknown setting %q; see: icore config --help", key)
			}
			r, f, _, err := app.Config()
			if err != nil {
				return err
			}
			res := configValue{Key: key}
			switch key {
			case "default_profile":
				res.Value, res.Source = f.DefaultProfile, string(config.SourceUser)
			case "update_check":
				v, _ := f.Get("", key)
				res.Value, res.Source = v, string(config.SourceUser)
			default:
				res.Profile = r.ProfileName
				switch key {
				case "app_url":
					res.Value = r.Profile.AppURL
				case "host":
					res.Value = r.Profile.Host
				case "client_id":
					res.Value = r.Profile.ClientID
				case "domains":
					res.Value = joinComma(r.Profile.Domains)
				case "output":
					res.Value = r.Profile.Output
				case "ca_cert":
					res.Value = r.Profile.CACert
				}
				res.Source = string(r.Sources[key])
			}
			if res.Source == "" {
				res.Source = "unset"
			}
			_ = k
			return app.print(res, func(w io.Writer) { fmt.Fprintln(w, res.Value) })
		},
	}
}

func newConfigSetCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "set <key> <value>",
		Short: "Store a setting in the user config",
		Example: `  icore config set app_url https://icore-123.0.azure.databricksapps.com
  icore config set default_profile staging`,
		Args:      cobra.ExactArgs(2),
		ValidArgs: keyNames(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return app.setConfig(args[0], args[1])
		},
	}
}

func newConfigUnsetCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:       "unset <key>",
		Short:     "Remove a setting from the user config",
		Example:   "  icore config unset domains\n  icore config unset ca_cert --profile staging",
		Args:      cobra.ExactArgs(1),
		ValidArgs: keyNames(),
		RunE: func(cmd *cobra.Command, args []string) error {
			return app.setConfig(args[0], "")
		},
	}
}

func (app *App) setConfig(key, value string) error {
	r, f, path, err := app.Config()
	if err != nil {
		return err
	}
	if err := f.Set(r.ProfileName, key, value); err != nil {
		return Usagef("%v", err)
	}
	if err := f.Save(path); err != nil {
		return err
	}
	stored, _ := f.Get(r.ProfileName, key)
	k, _ := config.LookupKey(key)
	res := configValue{Key: key, Value: stored, Source: string(config.SourceUser)}
	if k.Scope == "profile" {
		res.Profile = r.ProfileName
	}
	return app.print(res, func(w io.Writer) {
		scope := "global"
		if res.Profile != "" {
			scope = "profile " + res.Profile
		}
		if stored == "" {
			fmt.Fprintf(w, "Unset %s (%s)\n", key, scope)
		} else {
			fmt.Fprintf(w, "Set %s = %s (%s)\n", key, stored, scope)
		}
	})
}

func newConfigListCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Short:   "List every stored setting",
		Example: "  icore config list\n  icore config list --json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, f, path, err := app.Config()
			if err != nil {
				return err
			}
			entries := f.List()
			if entries == nil {
				entries = []config.Entry{}
			}
			return app.print(entries, func(w io.Writer) {
				if len(entries) == 0 {
					fmt.Fprintf(w, "No settings stored in %s. Run: icore init\n", path)
					return
				}
				tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
				fmt.Fprintln(tw, "PROFILE\tKEY\tVALUE")
				for _, e := range entries {
					p := e.Profile
					if p == "" {
						p = "(global)"
					}
					fmt.Fprintf(tw, "%s\t%s\t%s\n", p, e.Key, e.Value)
				}
				_ = tw.Flush()
			})
		},
	}
}

func keyNames() []string {
	out := make([]string, len(config.Keys))
	for i, k := range config.Keys {
		out[i] = k.Name
	}
	return out
}

func joinComma(v []string) string {
	s := ""
	for i, x := range v {
		if i > 0 {
			s += ","
		}
		s += x
	}
	return s
}
