package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"reflect"

	"go.yaml.in/yaml/v3"
)

// outputFormat is the effective format: --json wins, then --output / config.
func (a *App) outputFormat() string {
	if a.JSON {
		return "json"
	}
	if a.G.Output != "" {
		return a.G.Output
	}
	if r, _, _, err := a.Config(); err == nil && r.Profile.Output != "" {
		return r.Profile.Output
	}
	return "table"
}

// machine reports whether output is for programs rather than people.
func (a *App) machine() bool { return a.outputFormat() != "table" }

// print writes v to stdout in the chosen format. human renders the table form.
func (a *App) print(v any, human func(io.Writer)) error {
	switch a.outputFormat() {
	case "json":
		enc := json.NewEncoder(a.Stdout)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(v)
	case "jsonl":
		enc := json.NewEncoder(a.Stdout)
		enc.SetEscapeHTML(false)
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Slice {
			for i := 0; i < rv.Len(); i++ {
				if err := enc.Encode(rv.Index(i).Interface()); err != nil {
					return err
				}
			}
			return nil
		}
		return enc.Encode(v)
	case "yaml":
		// Round-trip through JSON so field names match the JSON contract.
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		var generic any
		if err := json.Unmarshal(b, &generic); err != nil {
			return err
		}
		out, err := yaml.Marshal(generic)
		if err != nil {
			return err
		}
		_, err = a.Stdout.Write(out)
		return err
	default:
		if human == nil {
			return fmt.Errorf("no table view for this result; use --json")
		}
		human(a.Stdout)
		return nil
	}
}
