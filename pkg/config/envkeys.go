// Limulus - Ultra-lightweight personal AI agent
// License: MIT
//
// Copyright (c) 2026 Limulus contributors

package config

import (
	"os"
	"path/filepath"

	"github.com/dddpeter/limulus/pkg"
)

// Runtime environment variable keys for the limulus process.
// These control the location of files and binaries at runtime and are read
// directly via os.Getenv / os.LookupEnv. All limulus-specific keys use the
// LIMULUS_ prefix. Reference these constants instead of inline string
// literals to keep all supported knobs visible in one place and to prevent
// typos.
const (
	// EnvHome overrides the base directory for all limulus data
	// (config, workspace, skills, auth store, …).
	// Default: ~/.limulus
	EnvHome = "LIMULUS_HOME"

	// EnvConfig overrides the full path to the JSON config file.
	// Default: $LIMULUS_HOME/config.json
	EnvConfig = "LIMULUS_CONFIG"

	// EnvBuiltinSkills overrides the directory from which built-in
	// skills are loaded.
	// Default: <cwd>/skills
	EnvBuiltinSkills = "LIMULUS_BUILTIN_SKILLS"

	// EnvBinary overrides the path to the limulus executable.
	// Used by the web launcher when spawning the gateway subprocess.
	// Default: resolved from the same directory as the current executable.
	EnvBinary = "LIMULUS_BINARY"

	// EnvGatewayHost overrides the host address for the gateway server.
	// Default: "localhost"
	EnvGatewayHost = "LIMULUS_GATEWAY_HOST"
)

func GetHome() string {
	homePath, _ := os.UserHomeDir()
	if limulusHome := os.Getenv(EnvHome); limulusHome != "" {
		homePath = limulusHome
	} else if homePath != "" {
		homePath = filepath.Join(homePath, pkg.DefaultLimulusHome)
	}
	if homePath == "" {
		homePath = "."
	}
	return homePath
}
