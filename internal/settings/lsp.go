package settings

import (
	"encoding/json"
	"errors"
	"strings"
)

const LSPServers = "lsp.servers"

// LSPServerConfig defines a user or workspace override for a language server.
// Setting Enabled to false explicitly disables auto-detected or inherited
// language servers for that language.
type LSPServerConfig struct {
	Enabled       *bool             `json:"enabled,omitempty"`
	Command       []string          `json:"command,omitempty"`
	ExtraCommands [][]string        `json:"extraCommands,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	InitOptions   map[string]any    `json:"initOptions,omitempty"`
	Settings      map[string]any    `json:"settings,omitempty"`
}

func (c LSPServerConfig) IsDisabled() bool {
	return c.Enabled != nil && !*c.Enabled
}

// ParseLSPServers parses the structured JSON stored under lsp.servers.
func ParseLSPServers(value string) (map[string]LSPServerConfig, error) {
	if strings.TrimSpace(value) == "" {
		return map[string]LSPServerConfig{}, nil
	}
	var raw map[string]LSPServerConfig
	if err := json.Unmarshal([]byte(value), &raw); err != nil || raw == nil {
		return nil, errors.New("lsp.servers must be a JSON object")
	}
	out := make(map[string]LSPServerConfig, len(raw))
	for lang, cfg := range raw {
		key := strings.ToLower(strings.TrimSpace(lang))
		if key == "" {
			return nil, errors.New("lsp.servers language key must not be empty")
		}
		cleaned := make([]string, 0, len(cfg.Command))
		for _, arg := range cfg.Command {
			if strings.TrimSpace(arg) == "" {
				continue
			}
			cleaned = append(cleaned, arg)
		}
		cfg.Command = cleaned
		if len(cfg.ExtraCommands) > 0 {
			var cleanedExtra [][]string
			for _, extra := range cfg.ExtraCommands {
				var args []string
				for _, arg := range extra {
					if strings.TrimSpace(arg) != "" {
						args = append(args, arg)
					}
				}
				if len(args) > 0 {
					cleanedExtra = append(cleanedExtra, args)
				}
			}
			cfg.ExtraCommands = cleanedExtra
		}
		if len(cfg.Command) == 0 && len(cfg.ExtraCommands) == 0 && cfg.Enabled == nil && len(cfg.Env) == 0 && len(cfg.InitOptions) == 0 && len(cfg.Settings) == 0 {
			continue
		}
		out[key] = cfg
	}
	return out, nil
}

// FormatLSPServers returns canonical JSON for lsp.servers, or "" when empty.
func FormatLSPServers(servers map[string]LSPServerConfig) string {
	if len(servers) == 0 {
		return ""
	}
	b, err := json.Marshal(servers)
	if err != nil {
		return ""
	}
	return string(b)
}
