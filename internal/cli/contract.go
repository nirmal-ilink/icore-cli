package cli

import (
	"github.com/nirmal-ilink/icore-cli/internal/agentsetup"
	"github.com/nirmal-ilink/icore-cli/internal/buildinfo"
	"github.com/nirmal-ilink/icore-cli/internal/core/api"
	"github.com/nirmal-ilink/icore-cli/internal/core/config"
	"github.com/nirmal-ilink/icore-cli/internal/mcpserver"
)

// Result types for commands whose JSON is not an API resource. Every command's JSON
// shape is a named Go type listed in outputContract, which generates docs/json and
// is pinned by golden tests: changing a field is a deliberate, reviewed change.

type logoutResult struct {
	Profile string `json:"profile"`
	Removed bool   `json:"removed"`
}

type tokenResult struct {
	AccessToken string `json:"access_token"`
	ExpiresAt   string `json:"expires_at,omitempty"`
}

type createdConnector struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type deletedConnector struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

type auditExport struct {
	File  string `json:"file"`
	Rows  int    `json:"rows"`
	Bytes int    `json:"bytes"`
}

// outputContract maps each command to the Go type its --json output has. A command
// that streams JSON Lines emits one element of the list type per line.
var outputContract = map[string]any{
	"icore version":          buildinfo.Info{},
	"icore upgrade":          upgradeResult{},
	"icore uninstall":        uninstallResult{},
	"icore init":             initResult{},
	"icore doctor":           doctorReport{},
	"icore auth login":       loginResult{},
	"icore auth status":      statusResult{},
	"icore auth logout":      logoutResult{},
	"icore auth token":       tokenResult{},
	"icore config get":       configValue{},
	"icore config set":       configValue{},
	"icore config unset":     configValue{},
	"icore config list":      []config.Entry{},
	"icore connector list":   []api.Connector{},
	"icore connector get":    api.Connector{},
	"icore connector create": createdConnector{},
	"icore connector test":   api.TestResult{},
	"icore connector delete": deletedConnector{},
	"icore run start":        api.StartedRun{},
	"icore run list":         []api.Run{},
	"icore run get":          api.RunDetail{},
	"icore run wait":         api.RunDetail{},
	"icore run logs":         []api.LogLine{},
	"icore run cancel":       api.CancelResult{},
	"icore entity list":      []api.Entity{},
	"icore entity get":       api.Entity{},
	"icore golden list":      []api.GoldenRecord{},
	"icore golden get":       api.GoldenRecordDetail{},
	"icore golden evidence":  map[string]any{}, // iCORE's evidence pack, passed through as iCORE defines it
	"icore pair list":        []api.Pair{},
	"icore pair get":         api.PairDetail{},
	"icore pair verdict":     api.Verdict{},
	"icore pair resolve":     api.Decision{},
	"icore pair undo":        api.Decision{},
	"icore review stats":     api.ReviewStats{},
	"icore review bulk":      api.BulkOutcome{},
	"icore review bulk-undo": api.BulkUndoResult{},
	"icore metrics":          api.MetricsResult{},
	"icore audit list":       []api.AuditEvent{},
	"icore audit export":     auditExport{},
	"icore domain list":      []api.Domain{},
	"icore mcp tools":        []mcpserver.ToolInfo{},
	"icore mcp config":       agentsetup.ClientConfig{},
	"icore mcp install":      agentsetup.InstallResult{},
	"icore skill install":    skillInstallResult{},
	"icore skill show":       skillShowResult{},
	"icore schema":           cliSchema{},
	"(error)":                jsonError{},
	"(dry run)":              dryRun{},
}

// noJSONOutput lists the commands that have no --json result, and why.
var noJSONOutput = map[string]string{
	"icore mcp serve": "stdout carries the MCP protocol (JSON-RPC), not a result",
	"icore":           "bare icore opens the interactive session on a terminal and prints the help elsewhere; icore schema describes everything as JSON",
	"icore shell":     "an interactive session for a person at a terminal; scripts run single commands",
}
