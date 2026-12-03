// Package aidfplugin embeds the aidf agent skill so the CLI can install it
// without a plugin marketplace (aidf skill install).
package aidfplugin

import "embed"

// Skill holds the skill folder. Paths inside start with "skills/aidf/".
//
//go:embed skills/aidf
var Skill embed.FS
