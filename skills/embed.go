// Package skills embeds the Agent Skills shipped with icore (agentskills.io format),
// so `icore skill install` can copy them without network access.
package skills

import _ "embed"

// ICORE is skills/icore/SKILL.md.
//
//go:embed icore/SKILL.md
var ICORE []byte
