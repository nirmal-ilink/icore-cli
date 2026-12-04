package cli

import (
	"bytes"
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
		enc := json.NewEncoder(c1Escaper{a.Stdout})
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(v)
	case "jsonl":
		enc := json.NewEncoder(c1Escaper{a.Stdout})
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

// c1Escaper rewrites C1 control characters (U+0080-U+009F, such as the 8-bit CSI
// U+009B) as JSON \u escapes. encoding/json leaves them raw, and some terminals obey
// them. Each Write from json.Encoder is one whole document, so runes are never split.
type c1Escaper struct{ w io.Writer }

func (e c1Escaper) Write(p []byte) (int, error) {
	if !hasC1(p) {
		return e.w.Write(p)
	}
	var b bytes.Buffer
	for _, r := range string(p) {
		if r >= 0x80 && r <= 0x9f {
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	if _, err := e.w.Write(b.Bytes()); err != nil {
		return 0, err
	}
	return len(p), nil
}

func hasC1(p []byte) bool {
	for _, r := range string(p) {
		if r >= 0x80 && r <= 0x9f {
			return true
		}
	}
	return false
}
