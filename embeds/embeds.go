package embeds

import (
	_ "embed"
)

// DefaultConfig contains the default configuration file content
//go:embed config.yaml
var DefaultConfig []byte
