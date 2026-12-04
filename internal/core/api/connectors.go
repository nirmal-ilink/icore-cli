package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/nirmal-ilink/icore-cli/internal/core/client"
	"github.com/nirmal-ilink/icore-cli/internal/core/redact"
)

// SecretFields lists the one secret field each connector type has (iCORE's
// SECRET_FIELDS). Secrets are never read from spec files or flags.
var SecretFields = map[string]string{
	"sqlserver":  "password",
	"databricks": "token",
	"fabric":     "clientSecret",
	"snowflake":  "password",
	"cosmosdb":   "accountKey",
	"oracle":     "password",
	"sap":        "password",
	"postgresql": "password",
	"mysql":      "password",
	"redshift":   "password",
	"bigquery":   "serviceAccountKey",
}

// ConnectorTypes are the types iCORE can create, in display order.
func ConnectorTypes() []string {
	out := make([]string, 0, len(SecretFields))
	for t := range SecretFields {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// Table is one source table a connector reads.
type Table struct {
	Schema          string `json:"schema" yaml:"schema"`
	Table           string `json:"table" yaml:"table"`
	LoadType        string `json:"load_type" yaml:"load_type"`
	WatermarkColumn string `json:"watermark_column,omitempty" yaml:"watermark_column"`
}

// EntityRef names a master entity.
type EntityRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Connector is the CLI's stable view of an iCORE connector. Secret values are never included.
type Connector struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Domain      string         `json:"domain"`
	Status      string         `json:"status"`
	Health      string         `json:"health"`
	Origin      string         `json:"origin"`
	Description string         `json:"description"`
	Tags        []string       `json:"tags"`
	Tables      []Table        `json:"tables"`
	UsedBy      []EntityRef    `json:"used_by"`
	Settings    map[string]any `json:"settings"`
	CreatedAt   string         `json:"created_at"`
	CreatedBy   string         `json:"created_by"`
	UpdatedAt   string         `json:"updated_at"`
}

type rawConnector struct {
	ConnectionID         string   `json:"connectionId"`
	ConnectionName       string   `json:"connectionName"`
	SourceType           string   `json:"sourceType"`
	Domain               string   `json:"domain"`
	Status               string   `json:"status"`
	DataOrigin           string   `json:"dataOrigin"`
	ConnectorDescription string   `json:"connectorDescription"`
	Tags                 []string `json:"tags"`
	TblConfiguration     map[string][]struct {
		TableName       string `json:"table_name"`
		LoadType        string `json:"load_type"`
		WatermarkColumn string `json:"watermark_column"`
	} `json:"tblConfiguration"`
	UsedBy []struct {
		EntityID   string `json:"entityId"`
		EntityName string `json:"entityName"`
	} `json:"usedBy"`
	ConnectionHealth struct {
		State string `json:"state"`
	} `json:"connectionHealth"`
	SourceConfiguration map[string]any `json:"sourceConfiguration"`
	CreatedAt           string         `json:"createdAt"`
	CreatedBy           string         `json:"createdBy"`
	UpdatedAt           string         `json:"updatedAt"`
}

func (r rawConnector) view() Connector {
	c := Connector{
		ID: r.ConnectionID, Name: r.ConnectionName, Type: r.SourceType, Domain: r.Domain, Status: r.Status,
		Health: r.ConnectionHealth.State, Origin: r.DataOrigin, Description: r.ConnectorDescription,
		Tags: nonNil(r.Tags), Tables: []Table{}, UsedBy: []EntityRef{}, Settings: map[string]any{},
		CreatedAt: isoTime(r.CreatedAt), CreatedBy: r.CreatedBy, UpdatedAt: isoTime(r.UpdatedAt),
	}
	schemas := make([]string, 0, len(r.TblConfiguration))
	for s := range r.TblConfiguration {
		schemas = append(schemas, s)
	}
	sort.Strings(schemas)
	for _, s := range schemas {
		for _, t := range r.TblConfiguration[s] {
			c.Tables = append(c.Tables, Table{Schema: s, Table: t.TableName, LoadType: t.LoadType, WatermarkColumn: t.WatermarkColumn})
		}
	}
	for _, u := range r.UsedBy {
		c.UsedBy = append(c.UsedBy, EntityRef{ID: u.EntityID, Name: u.EntityName})
	}
	// Never surface a secret, not even masked, under any name or at any depth.
	c.Settings = redact.PublicMap(r.SourceConfiguration, SecretFields[r.SourceType])
	return c
}

// Connectors lists connectors, optionally limited to domains.
func (a *API) Connectors(ctx context.Context, domains []string) ([]Connector, error) {
	q := url.Values{}
	if len(domains) > 0 {
		q.Set("domains", strings.Join(domains, ","))
	}
	var body struct {
		Connectors []rawConnector `json:"connectors"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/connectors", Query: q}, &body); err != nil {
		return nil, err
	}
	out := make([]Connector, len(body.Connectors))
	for i, r := range body.Connectors {
		out[i] = r.view()
	}
	return out, nil
}

// Connector returns one connector by id (iCORE has no per-id route; the list is filtered).
func (a *API) Connector(ctx context.Context, id string) (*Connector, error) {
	all, err := a.Connectors(ctx, nil)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if strings.EqualFold(all[i].ID, id) {
			return &all[i], nil
		}
	}
	return nil, &client.Error{Kind: client.KindNotFound, Status: 404, Message: fmt.Sprintf("connector %s not found", id)}
}

// ConnectorSpec is what `icore connector create` reads from a file. It never holds the secret.
type ConnectorSpec struct {
	Type        string         `json:"type" yaml:"type"`
	Name        string         `json:"name" yaml:"name"`
	Domain      string         `json:"domain" yaml:"domain"`
	Description string         `json:"description,omitempty" yaml:"description"`
	Tags        []string       `json:"tags,omitempty" yaml:"tags"`
	Settings    map[string]any `json:"settings" yaml:"settings"`
	Tables      []Table        `json:"tables" yaml:"tables"`
}

// Validate checks a spec before anything is sent.
func (s *ConnectorSpec) Validate() error {
	secret, ok := SecretFields[s.Type]
	if !ok {
		return fmt.Errorf("type %q is not one of %s", s.Type, strings.Join(ConnectorTypes(), ", "))
	}
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("name is required")
	}
	if s.Domain == "" {
		return fmt.Errorf("domain is required")
	}
	for _, c := range s.Domain {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_') {
			return fmt.Errorf("domain %q may only contain lowercase letters, digits and '_'", s.Domain)
		}
	}
	if k := redact.FindSecretKey(s.Settings, ""); k != "" {
		return fmt.Errorf("settings.%s looks like a secret; secrets are never read from files (use --secret-stdin, --secret-env or the prompt)", k)
	}
	for k, v := range s.Settings {
		if strings.EqualFold(k, secret) || redact.LooksMasked(v) {
			return fmt.Errorf("settings.%s looks like a secret; secrets are never read from files (use --secret-stdin, --secret-env or the prompt)", k)
		}
		if k == "connectorType" || k == "connectionName" {
			return fmt.Errorf("settings.%s is set from the spec's type/name, not from settings", k)
		}
	}
	if len(s.Tables) == 0 {
		return fmt.Errorf("tables: at least one table is required")
	}
	for i, t := range s.Tables {
		if t.Schema == "" || t.Table == "" {
			return fmt.Errorf("tables[%d]: schema and table are required", i)
		}
		if t.LoadType == "" {
			s.Tables[i].LoadType = "full"
		} else if t.LoadType != "full" && t.LoadType != "incremental" {
			return fmt.Errorf("tables[%d].load_type must be full or incremental", i)
		}
		if s.Tables[i].LoadType == "incremental" && t.WatermarkColumn == "" {
			return fmt.Errorf("tables[%d]: an incremental load needs watermark_column", i)
		}
	}
	return nil
}

// CreateRequest is the POST /api/connectors body built from a spec and its secret.
func (s *ConnectorSpec) CreateRequest(secret string) map[string]any {
	form := map[string]any{}
	for k, v := range s.Settings {
		form[k] = v
	}
	form["connectorType"] = s.Type
	form["connectionName"] = s.Name
	form[SecretFields[s.Type]] = secret
	tbl := map[string][]map[string]string{}
	for _, t := range s.Tables {
		tbl[t.Schema] = append(tbl[t.Schema], map[string]string{"table_name": t.Table, "load_type": t.LoadType, "watermark_column": t.WatermarkColumn})
	}
	body := map[string]any{"formValues": form, "selectedTables": tbl, "domain": s.Domain}
	if s.Description != "" {
		body["connectorDescription"] = s.Description
	}
	if len(s.Tags) > 0 {
		body["tags"] = s.Tags
	}
	return body
}

// RedactedCreateRequest is CreateRequest with the secret replaced, for --dry-run output.
func (s *ConnectorSpec) RedactedCreateRequest() map[string]any {
	b := s.CreateRequest("REDACTED")
	return b
}

// CreateConnector creates a connector and returns its id. Not retried: a repeat could create a duplicate.
func (a *API) CreateConnector(ctx context.Context, spec *ConnectorSpec, secret string) (string, error) {
	var body struct {
		ConnectionID string `json:"connectionId"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodPost, Path: "/api/connectors", Body: spec.CreateRequest(secret), Sensitive: true}, &body); err != nil {
		return "", err
	}
	return body.ConnectionID, nil
}

// DeleteConnector deletes a connector and its stored secret. Safe to repeat.
func (a *API) DeleteConnector(ctx context.Context, id string) error {
	_, err := a.C.Do(ctx, client.Request{Method: http.MethodDelete, Path: "/api/connectors", Body: map[string]string{"connectionId": id}, Idempotent: true}, nil)
	return err
}

// TestResult is the outcome of a connection test.
type TestResult struct {
	ConnectorID string         `json:"connector_id"`
	Success     bool           `json:"success"`
	Message     string         `json:"message"`
	DurationMs  int64          `json:"duration_ms"`
	Details     map[string]any `json:"details,omitempty"`
}

// TestConnector tests a saved connector with its stored secret (iCORE resolves the
// secret from the connector id; it never leaves the server).
func (a *API) TestConnector(ctx context.Context, c *Connector) (*TestResult, error) {
	config := map[string]any{}
	for k, v := range c.Settings {
		config[k] = v
	}
	if f := SecretFields[c.Type]; f != "" {
		config[f] = "" // blank = use the saved secret
	}
	var body struct {
		Success    bool            `json:"success"`
		Message    string          `json:"message"`
		DurationMs int64           `json:"durationMs"`
		Details    json.RawMessage `json:"details"`
	}
	req := client.Request{Method: http.MethodPost, Path: "/api/connectors/test",
		Body: map[string]any{"connectorType": c.Type, "config": config, "connectionId": c.ID}, Idempotent: true, Sensitive: true}
	if _, err := a.C.Do(ctx, req, &body); err != nil {
		return nil, err
	}
	res := &TestResult{ConnectorID: c.ID, Success: body.Success, Message: body.Message, DurationMs: body.DurationMs}
	if len(body.Details) > 0 {
		_ = json.Unmarshal(body.Details, &res.Details)
	}
	return res, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
