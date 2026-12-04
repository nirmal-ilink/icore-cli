package cli

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/nirmal-ilink/icore-cli/internal/core/api"
)

func newConnectorCmd(app *App) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "connector",
		Aliases: []string{"connectors"},
		Short:   "Manage source connectors",
		Long: `List, inspect, create, test and delete the source systems iCORE reads from.

Secrets (passwords, tokens, keys) are stored in Databricks Secrets by iCORE and
never shown. When you create a connector, icore reads the secret from a prompt,
stdin or an environment variable, never from a file or a flag value.`,
		Example: `  icore connector list
  icore connector get 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1
  icore connector test 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1
  icore connector create -f source.yaml --secret-env SQL_PASSWORD`,
	}
	cmd.AddCommand(newConnectorListCmd(app), newConnectorGetCmd(app), newConnectorCreateCmd(app),
		newConnectorTestCmd(app), newConnectorDeleteCmd(app))
	return cmd
}

func newConnectorListCmd(app *App) *cobra.Command {
	var origin, typ string
	var lo listOpts
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List connectors",
		Example: `  icore connector list
  icore connector list --domain healthcare --type sqlserver
  icore connector list -q            # ids only`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := lo.validate(); err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			r, _, _, _ := app.Config()
			all, err := a.Connectors(cmd.Context(), r.Profile.Domains)
			if err != nil {
				return err
			}
			var out []api.Connector
			for _, c := range all {
				if (origin == "" || c.Origin == origin) && (typ == "" || c.Type == typ) {
					out = append(out, c)
				}
			}
			page, total := sliceList(out, lo)
			return printList(app, page, total, func(c api.Connector) string { return c.ID },
				[]string{"ID", "NAME", "TYPE", "DOMAIN", "STATUS", "ORIGIN", "TABLES"},
				func(c api.Connector) []string {
					return []string{c.ID, c.Name, c.Type, c.Domain, c.Status, c.Origin, fmt.Sprint(len(c.Tables))}
				})
		},
	}
	cmd.Flags().StringVar(&origin, "origin", "", "only real, eval or demo connectors")
	cmd.Flags().StringVar(&typ, "type", "", "only this connector type (e.g. sqlserver, databricks)")
	lo.register(cmd, 100)
	return cmd
}

func newConnectorGetCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:     "get <connector-id>",
		Short:   "Show one connector (never its secret)",
		Example: "  icore connector get 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1\n  icore connector get 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1 --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			if err := checkID("connector id", args[0]); err != nil {
				return err
			}
			c, err := a.Connector(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return app.print(c, func(w io.Writer) {
				app.table(w, []string{"FIELD", "VALUE"}, [][]string{
					{"id", c.ID}, {"name", c.Name}, {"type", c.Type}, {"domain", c.Domain}, {"status", c.Status},
					{"health", orDash(c.Health)}, {"origin", c.Origin}, {"description", orDash(c.Description)},
					{"tags", orDash(strings.Join(c.Tags, ", "))}, {"created", shortTime(c.CreatedAt) + " by " + orDash(c.CreatedBy)},
					{"updated", shortTime(c.UpdatedAt)},
				})
				fmt.Fprintln(w)
				rows := [][]string{}
				for _, t := range c.Tables {
					rows = append(rows, []string{t.Schema, t.Table, t.LoadType, orDash(t.WatermarkColumn)})
				}
				app.table(w, []string{"SCHEMA", "TABLE", "LOAD", "WATERMARK"}, rows)
				if len(c.UsedBy) > 0 {
					names := make([]string, len(c.UsedBy))
					for i, u := range c.UsedBy {
						names[i] = u.Name
					}
					fmt.Fprintf(w, "\nUsed by: %s\n", oneLine(strings.Join(names, ", ")))
				}
			})
		},
	}
}

func newConnectorCreateCmd(app *App) *cobra.Command {
	var file, secretEnv string
	var secretStdin, dryRun bool
	cmd := &cobra.Command{
		Use:   "create -f <spec>",
		Short: "Create a connector from a spec file",
		Long: `Create a connector from a YAML or JSON spec. The spec holds everything except the
secret; icore asks for the secret (no echo), or reads it from stdin
(--secret-stdin) or an environment variable (--secret-env NAME).

Spec fields: type, name, domain, description, tags, settings (the type's
connection fields), tables (schema, table, load_type full|incremental,
watermark_column). Secret field per type: sqlserver/oracle/sap/postgresql/
mysql/redshift/snowflake password, databricks token, fabric clientSecret,
cosmosdb accountKey, bigquery serviceAccountKey.

Example spec (sqlserver):
  type: sqlserver
  name: CRM production
  domain: healthcare
  settings: {server: crm.example.com, port: 1433, database: crm, user: icore_reader}
  tables:
    - {schema: dbo, table: providers, load_type: full}

Requires the Admin or Developer role. Not retried automatically: if the
connection drops, check with icore connector list before creating again.`,
		Example: `  icore connector create -f crm.yaml
  icore connector create -f crm.yaml --secret-env CRM_PASSWORD
  icore connector create -f crm.yaml --dry-run --json
  cat crm.json | icore connector create -f - --secret-env CRM_PASSWORD`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var spec api.ConnectorSpec
			if err := app.readSpec(file, &spec); err != nil {
				return err
			}
			if err := spec.Validate(); err != nil {
				return Usagef("spec: %v", err)
			}
			if dryRun {
				return app.printDryRun(http.MethodPost, "/api/connectors", spec.RedactedCreateRequest())
			}
			secret, err := app.connectorSecret(spec.Type, secretEnv, secretStdin, file == "-")
			if err != nil {
				return err
			}
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			id, err := a.CreateConnector(cmd.Context(), &spec, secret)
			if err != nil {
				return redactSecret(err, secret)
			}
			res := createdConnector{ID: id, Name: spec.Name}
			if err := app.print(res, func(w io.Writer) { fmt.Fprintf(w, "Created connector %q (%s)\n", spec.Name, oneLine(id)) }); err != nil {
				return err
			}
			app.hint("Next: icore connector test %s", id)
			return nil
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "spec file (YAML or JSON), or - for stdin")
	cmd.Flags().StringVar(&secretEnv, "secret-env", "", "read the secret from this environment variable")
	cmd.Flags().BoolVar(&secretStdin, "secret-stdin", false, "read the secret from stdin")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "validate the spec and show the request without sending it")
	return cmd
}

// connectorSecret gets the secret for a connector type without it ever being a flag value.
func (app *App) connectorSecret(typ, env string, fromStdin, specOnStdin bool) (string, error) {
	field := api.SecretFields[typ]
	switch {
	case env != "" && fromStdin:
		return "", Usagef("use either --secret-env or --secret-stdin")
	case env != "":
		v := os.Getenv(env)
		if v == "" {
			return "", Usagef("environment variable %s is empty or not set", env)
		}
		return v, nil
	case fromStdin:
		if specOnStdin {
			return "", Usagef("the spec is already read from stdin; use --secret-env for the secret")
		}
		return readSecretValue(app, "", typ == "bigquery")
	case app.IsInteractive():
		if typ == "bigquery" {
			return "", Usagef("a BigQuery service-account key is multi-line JSON: pass it with --secret-stdin or --secret-env")
		}
		return readSecretValue(app, fmt.Sprintf("%s (%s, not shown): ", field, typ), false)
	}
	return "", Usagef("no %s given: pass --secret-env NAME or --secret-stdin (secrets are never read from files or flags)", field)
}

func newConnectorTestCmd(app *App) *cobra.Command {
	return &cobra.Command{
		Use:   "test <connector-id>",
		Short: "Test a saved connector's connection",
		Long: `Ask iCORE to connect to the source with the connector's saved settings and secret.
Databricks sources are checked with a SQL query; other sources run a short
Databricks job, which can take up to about two minutes. Exits 1 when the
connection fails. Requires the Admin or Developer role.`,
		Example: "  icore connector test 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1\n  icore connector test 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1 --json",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			if err := checkID("connector id", args[0]); err != nil {
				return err
			}
			c, err := a.Connector(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			sp := app.startSpinner(fmt.Sprintf("Testing %s (%s)...", c.Name, c.Type))
			res, err := a.TestConnector(cmd.Context(), c)
			sp.Stop()
			if ierr := interrupted(cmd.Context(), "the test may still finish on the server"); ierr != nil {
				return ierr
			}
			if err != nil {
				return err
			}
			if perr := app.print(res, func(w io.Writer) {
				state := "OK"
				if !res.Success {
					state = "FAILED"
				}
				fmt.Fprintf(w, "%s  %s (%d ms)\n", state, res.Message, res.DurationMs)
			}); perr != nil {
				return perr
			}
			if !res.Success {
				return &Error{Code: ExitError, Message: "connection test failed: " + res.Message}
			}
			return nil
		},
	}
}

func newConnectorDeleteCmd(app *App) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "delete <connector-id>",
		Short: "Delete a connector and its stored secret",
		Long: `Delete a connector and the secret iCORE stored for it. This cannot be undone.
Asks for confirmation in a terminal; scripts must pass --yes. Requires the Admin
or Developer role.`,
		Example: `  icore connector delete 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1
  icore connector delete 7ad82d6f-051e-40ae-9ea0-cc4971e7e3d1 --yes --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			a, _, err := app.API(cmd.Context())
			if err != nil {
				return err
			}
			if err := checkID("connector id", args[0]); err != nil {
				return err
			}
			c, err := a.Connector(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if dryRun {
				return app.printDryRun(http.MethodDelete, "/api/connectors", map[string]string{"connectionId": c.ID})
			}
			if len(c.UsedBy) > 0 && !app.machine() {
				fmt.Fprintf(app.Stderr, "Warning: %q is used by %d master entit%s.\n", c.Name, len(c.UsedBy), plural(len(c.UsedBy), "y", "ies"))
			}
			if err := app.Confirm(fmt.Sprintf("Delete connector %q (%s) and its stored secret? This cannot be undone.", c.Name, c.ID)); err != nil {
				return err
			}
			if err := a.DeleteConnector(cmd.Context(), c.ID); err != nil {
				return err
			}
			return app.print(deletedConnector{ID: c.ID, Deleted: true}, func(w io.Writer) {
				fmt.Fprintf(w, "Deleted connector %q (%s)\n", c.Name, oneLine(c.ID))
			})
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show the request without sending it")
	return cmd
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// redactSecret removes the secret from an error message, in case a server echoes input.
func redactSecret(err error, secret string) error {
	if secret == "" || len(secret) < 4 {
		return err
	}
	e := asError(err)
	if strings.Contains(e.Message, secret) || strings.Contains(e.Hint, secret) {
		e.Message = strings.ReplaceAll(e.Message, secret, "[redacted]")
		e.Hint = strings.ReplaceAll(e.Hint, secret, "[redacted]")
		e.Err = nil
	}
	return e
}
