package cli

import (
	"fmt"
	"sort"
	"strings"
)

// renderReference renders docs/reference.md: every command with its usage, flags,
// examples, exit behaviour and a link to its JSON Schema, generated from the command
// tree so it cannot fall behind the code (TestReferenceUpToDate).
func renderReference(s cliSchema) string {
	var b strings.Builder
	b.WriteString("# icore command reference\n\n")
	b.WriteString("Generated from the command tree by `icore schema --format markdown`; do not edit by hand.\n")
	b.WriteString("Every command also takes the [global flags](#global-flags). `icore <command> --help` shows the same text.\n\n")

	// Index grouped by top-level command.
	groups := map[string][]commandSchema{}
	var order []string
	for _, c := range s.Commands {
		if !c.Runnable {
			continue
		}
		top := strings.Fields(c.Path)[1]
		if _, ok := groups[top]; !ok {
			order = append(order, top)
		}
		groups[top] = append(groups[top], c)
	}
	sort.Strings(order)
	b.WriteString("## Commands\n\n| Command | What it does |\n|---|---|\n")
	for _, g := range order {
		for _, c := range groups[g] {
			fmt.Fprintf(&b, "| [`%s`](#%s) | %s |\n", c.Path, anchor(c.Path), mdCell(c.Short))
		}
	}

	b.WriteString("\n## Global flags\n\n| Flag | Type | Default | Meaning |\n|---|---|---|---|\n")
	writeFlagTable(&b, s.GlobalFlags)

	b.WriteString("\n## Exit codes\n\n| Code | Name | Meaning |\n|---|---|---|\n")
	for _, e := range s.ExitCodes {
		fmt.Fprintf(&b, "| %d | `%s` | %s |\n", e.Code, e.Name, mdCell(e.Meaning))
	}
	b.WriteString("\nWith `--json` (or `-o json`/`yaml`/`jsonl`) an error is written to stderr as `{\"error\": {\"code\", \"exit_code\", \"message\", \"hint\", \"retryable\", \"request_id\"}}`.\n")

	b.WriteString("\n## Environment variables\n\n| Variable | Meaning |\n|---|---|\n")
	for _, e := range s.Environment {
		fmt.Fprintf(&b, "| `%s` | %s |\n", e.Name, mdCell(e.Meaning))
	}

	for _, g := range order {
		fmt.Fprintf(&b, "\n## %s\n", g)
		for _, c := range groups[g] {
			fmt.Fprintf(&b, "\n### %s\n\n%s\n", c.Path, c.Short)
			if c.Long != "" && strings.TrimSpace(c.Long) != strings.TrimSpace(c.Short) {
				fmt.Fprintf(&b, "\n%s\n", strings.TrimSpace(c.Long))
			}
			fmt.Fprintf(&b, "\n```\n%s\n```\n", c.Usage)
			if len(c.Aliases) > 0 {
				fmt.Fprintf(&b, "\nAliases: %s\n", "`"+strings.Join(c.Aliases, "`, `")+"`")
			}
			if len(c.Flags) > 0 {
				b.WriteString("\n| Flag | Type | Default | Meaning |\n|---|---|---|---|\n")
				writeFlagTable(&b, c.Flags)
			}
			if len(c.Examples) > 0 {
				b.WriteString("\nExamples:\n\n```sh\n" + strings.Join(c.Examples, "\n") + "\n```\n")
			}
			if c.OutputSchema != nil {
				fmt.Fprintf(&b, "\n`--json` output: [%s](json/%s)\n", schemaDocName(c.Path), schemaDocName(c.Path))
			} else if reason := noJSONOutput[c.Path]; reason != "" {
				fmt.Fprintf(&b, "\nNo `--json` result: %s.\n", reason)
			}
		}
	}

	b.WriteString("\n## Help topics\n")
	for _, t := range s.HelpTopics {
		fmt.Fprintf(&b, "\n### icore help %s\n\n%s\n\n```\n%s\n```\n", t.Name, t.Short, strings.TrimSpace(t.Text))
	}
	return b.String()
}

func writeFlagTable(b *strings.Builder, fs []flagSchema) {
	for _, f := range fs {
		name := "`--" + f.Name + "`"
		if f.Shorthand != "" {
			name = "`-" + f.Shorthand + "`, " + name
		}
		def := f.Default
		if def == "" || def == "[]" || (f.Type == "bool" && def == "false") {
			def = ""
		} else {
			def = "`" + def + "`"
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s |\n", name, f.Type, def, mdCell(f.Usage))
	}
}

// anchor is GitHub's heading anchor for "### icore run start".
func anchor(path string) string {
	return strings.ReplaceAll(strings.ToLower(path), " ", "-")
}

func mdCell(s string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ").Replace(s)
}
