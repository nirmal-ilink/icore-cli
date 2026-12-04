package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/nirmal-ilink/icore-cli/internal/core/client"
)

// Entity is the CLI's stable view of a master entity.
type Entity struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Template    string          `json:"template"`
	Domain      string          `json:"domain"`
	Active      bool            `json:"active"`
	Owner       string          `json:"owner"`
	Attributes  []string        `json:"attributes"`
	CreatedAt   string          `json:"created_at"`
	CreatedBy   string          `json:"created_by"`
	UpdatedAt   string          `json:"updated_at"`
	Schema      json.RawMessage `json:"schema,omitempty"`
}

type rawEntity struct {
	EntityID          string          `json:"entityId"`
	EntityName        string          `json:"entityName"`
	EntityDescription *string         `json:"entityDescription"`
	EntityTemplateID  *string         `json:"entityTemplateId"`
	DomainContext     *string         `json:"domainContext"`
	IsActive          bool            `json:"isActive"`
	OwnerEmail        *string         `json:"ownerEmail"`
	SchemaDefinition  json.RawMessage `json:"schemaDefinition"`
	CreatedAt         *string         `json:"createdAt"`
	CreatedBy         *string         `json:"createdBy"`
	UpdatedAt         *string         `json:"updatedAt"`
}

// attributeNames reads attribute names from iCORE's schemaDefinition, in source
// order. It is usually an object of name -> {type, nullable}; older entities use
// {"attributes":[{"name":...}]} or a list of attributes.
func attributeNames(raw json.RawMessage) []string {
	names := []string{}
	var wrapped struct {
		Attributes []struct {
			Name string `json:"name"`
		} `json:"attributes"`
	}
	if json.Unmarshal(raw, &wrapped) == nil && len(wrapped.Attributes) > 0 {
		for _, a := range wrapped.Attributes {
			names = append(names, a.Name)
		}
		return names
	}
	var list []struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(raw, &list) == nil {
		for _, a := range list {
			names = append(names, a.Name)
		}
		return names
	}
	// Object form: read top-level keys in order.
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return names
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return names
		}
		if k, ok := tok.(string); ok {
			names = append(names, k)
		}
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return names
		}
	}
	return names
}

func (r rawEntity) view(withSchema bool) Entity {
	e := Entity{ID: r.EntityID, Name: r.EntityName, Description: str(r.EntityDescription), Template: str(r.EntityTemplateID),
		Domain: str(r.DomainContext), Active: r.IsActive, Owner: str(r.OwnerEmail), Attributes: attributeNames(r.SchemaDefinition),
		CreatedAt: isoTime(str(r.CreatedAt)), CreatedBy: str(r.CreatedBy), UpdatedAt: isoTime(str(r.UpdatedAt))}
	if withSchema && len(r.SchemaDefinition) > 0 && string(r.SchemaDefinition) != "null" {
		e.Schema = r.SchemaDefinition
	}
	return e
}

// Entities lists master entities.
func (a *API) Entities(ctx context.Context, activeOnly bool, domains []string) ([]Entity, error) {
	q := url.Values{}
	if activeOnly {
		q.Set("activeOnly", "true")
	}
	if len(domains) > 0 {
		q.Set("domains", strings.Join(domains, ","))
	}
	var body struct {
		Entities []rawEntity `json:"entities"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/master-entities", Query: q}, &body); err != nil {
		return nil, err
	}
	out := make([]Entity, len(body.Entities))
	for i, r := range body.Entities {
		out[i] = r.view(false)
	}
	return out, nil
}

// Entity returns one master entity with its schema.
func (a *API) Entity(ctx context.Context, id string) (*Entity, error) {
	var body struct {
		Entity rawEntity `json:"entity"`
	}
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: "/api/master-entities/" + url.PathEscape(id)}, &body); err != nil {
		return nil, err
	}
	e := body.Entity.view(true)
	return &e, nil
}

// GoldenRecord is the CLI's stable view of a golden record.
type GoldenRecord struct {
	ID           string          `json:"id"`
	EntityID     string          `json:"entity_id"`
	MasterID     string          `json:"master_id"`
	RecordKey    string          `json:"record_key"`
	Status       string          `json:"status"`
	ReviewStatus string          `json:"review_status"`
	Version      *int64          `json:"version"`
	MemberCount  *int64          `json:"member_count"`
	MergedInto   string          `json:"merged_into"`
	Origin       string          `json:"origin"`
	Attributes   json.RawMessage `json:"attributes"`
	Provenance   json.RawMessage `json:"provenance,omitempty"`
	CreatedByRun string          `json:"created_by_run"`
	CreatedAt    string          `json:"created_at"`
	UpdatedAt    string          `json:"updated_at"`
	UpdatedBy    string          `json:"updated_by"`
}

type rawGolden struct {
	GoldenRecordID   string          `json:"goldenRecordId"`
	EntityID         string          `json:"entityId"`
	MasterID         *string         `json:"masterId"`
	RecordKey        *string         `json:"recordKey"`
	Status           *string         `json:"status"`
	ReviewStatus     *string         `json:"reviewStatus"`
	Version          json.RawMessage `json:"version"`
	MemberCount      json.RawMessage `json:"memberCount"`
	MergedInto       *string         `json:"mergedInto"`
	DataOrigin       *string         `json:"dataOrigin"`
	AttributeValues  json.RawMessage `json:"attributeValues"`
	SourceProvenance json.RawMessage `json:"sourceProvenance"`
	CreatedByRunID   *string         `json:"createdByRunId"`
	CreatedAt        *string         `json:"createdAt"`
	UpdatedAt        *string         `json:"updatedAt"`
	UpdatedBy        *string         `json:"updatedBy"`
}

func (r rawGolden) view(withProvenance bool) GoldenRecord {
	g := GoldenRecord{ID: r.GoldenRecordID, EntityID: r.EntityID, MasterID: str(r.MasterID), RecordKey: str(r.RecordKey),
		Status: str(r.Status), ReviewStatus: str(r.ReviewStatus), Version: numPtr(r.Version), MemberCount: numPtr(r.MemberCount),
		MergedInto: str(r.MergedInto), Origin: str(r.DataOrigin), Attributes: r.AttributeValues, CreatedByRun: str(r.CreatedByRunID),
		CreatedAt: isoTime(str(r.CreatedAt)), UpdatedAt: isoTime(str(r.UpdatedAt)), UpdatedBy: str(r.UpdatedBy)}
	if len(g.Attributes) == 0 || string(g.Attributes) == "null" {
		g.Attributes = json.RawMessage("{}")
	}
	if withProvenance && len(r.SourceProvenance) > 0 && string(r.SourceProvenance) != "null" {
		g.Provenance = r.SourceProvenance
	}
	return g
}

// GoldenRecordsPage lists golden records of an entity; pageSize is at most 100.
func (a *API) GoldenRecordsPage(ctx context.Context, entityID string, includeRetired bool, page, pageSize int) (Page[GoldenRecord], error) {
	q := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(pageSize)}}
	if includeRetired {
		q.Set("includeRetired", "true")
	}
	var body struct {
		Records []rawGolden `json:"records"`
		Total   int         `json:"total"`
	}
	path := "/api/master-entities/" + url.PathEscape(entityID) + "/golden-records"
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: path, Query: q}, &body); err != nil {
		return Page[GoldenRecord]{}, err
	}
	out := make([]GoldenRecord, len(body.Records))
	for i, r := range body.Records {
		out[i] = r.view(false)
	}
	return Page[GoldenRecord]{Items: out, Total: body.Total}, nil
}

// GoldenRecordDetail is a golden record with its version history.
type GoldenRecordDetail struct {
	GoldenRecord
	History json.RawMessage `json:"history"`
}

// GoldenRecord returns one golden record with history and provenance.
func (a *API) GoldenRecord(ctx context.Context, entityID, recordID string) (*GoldenRecordDetail, error) {
	var body struct {
		Record  rawGolden       `json:"record"`
		History json.RawMessage `json:"history"`
	}
	path := "/api/master-entities/" + url.PathEscape(entityID) + "/golden-records/" + url.PathEscape(recordID)
	if _, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: path}, &body); err != nil {
		return nil, err
	}
	d := &GoldenRecordDetail{GoldenRecord: body.Record.view(true), History: body.History}
	if len(d.History) == 0 || string(d.History) == "null" {
		d.History = json.RawMessage("[]")
	}
	return d, nil
}

// GoldenEvidence returns iCORE's evidence pack for a golden record, as iCORE builds it.
func (a *API) GoldenEvidence(ctx context.Context, entityID, recordID string) (json.RawMessage, error) {
	path := "/api/master-entities/" + url.PathEscape(entityID) + "/golden-records/" + url.PathEscape(recordID) + "/evidence"
	res, err := a.C.Do(ctx, client.Request{Method: http.MethodGet, Path: path}, nil)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(res.Body), nil
}
