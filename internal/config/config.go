// Package config remembers the projects Lore has attached to.
package config

import (
	"encoding/json"
	"os"
	"path/filepath"

	"lore/internal/fsutil"
)

// Project is a recently opened folder.
type Project struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

// Config is stored outside the project so it is not part of its history.
type Config struct {
	Projects []Project `json:"projects"`
	// SuppressCloudWarnings hides the notices about Freebuff Cloud chats that
	// have no local transcript. They are expected, not a fault, so a user who
	// knows that can stop being told on every project.
	SuppressCloudWarnings bool `json:"suppressCloudWarnings,omitempty"`
}

// Dir is Lore's per-user configuration directory.
func Dir() string {
	if dir := os.Getenv("LORE_CONFIG_DIR"); dir != "" {
		return dir
	}
	if os.Getenv("APPDATA") != "" {
		return filepath.Join(os.Getenv("APPDATA"), "Lore")
	}
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "lore")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "lore")
}

func path() string {
	return filepath.Join(Dir(), "config.json")
}

// Load reads the config, returning an empty one when missing or unreadable.
func Load() *Config {
	cfg := &Config{}
	raw, err := os.ReadFile(path())
	if err != nil {
		return cfg
	}
	if json.Unmarshal(raw, cfg) != nil {
		return &Config{}
	}
	return cfg
}

// Save writes the config atomically.
func (c *Config) Save() error {
	out, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.Write(path(), append(out, '\n'))
}

// Remember records an attached project at the front of the list.
func (c *Config) Remember(path, name string) {
	kept := make([]Project, 0, len(c.Projects)+1)
	kept = append(kept, Project{Path: path, Name: name})
	for _, project := range c.Projects {
		if project.Path != path {
			kept = append(kept, project)
		}
	}
	if len(kept) > 20 {
		kept = kept[:20]
	}
	c.Projects = kept
}
