package internal

import (
	"os"
	"path/filepath"

	"github.com/dddpeter/limulus/pkg"
	"github.com/dddpeter/limulus/pkg/config"
	"github.com/dddpeter/limulus/pkg/logger"
)

const Logo = pkg.Logo

// GetLimulusHome returns the limulus home directory.
// Priority: $LIMULUS_HOME > ~/.limulus
func GetLimulusHome() string {
	return config.GetHome()
}

func GetConfigPath() string {
	if configPath := os.Getenv(config.EnvConfig); configPath != "" {
		return configPath
	}
	return filepath.Join(GetLimulusHome(), "config.json")
}

func LoadConfig() (*config.Config, error) {
	cfg, err := config.LoadConfig(GetConfigPath())
	if err != nil {
		return nil, err
	}
	logger.SetLevelFromString(cfg.Gateway.LogLevel)
	return cfg, nil
}

// FormatBuildInfo returns build time and go version info
// Deprecated: Use pkg/config.FormatBuildInfo instead
func FormatBuildInfo() (string, string) {
	return config.FormatBuildInfo()
}

// GetVersion returns the version string
// Deprecated: Use pkg/config.GetVersion instead
func GetVersion() string {
	return config.GetVersion()
}
