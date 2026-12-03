// Limulus - Ultra-lightweight personal AI agent
// Inspired by and based on nanobot: https://github.com/HKUDS/nanobot
// License: MIT
//
// Copyright (c) 2026 Limulus contributors

package main

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/dddpeter/limulus/cmd/limulus/internal"
	"github.com/dddpeter/limulus/cmd/limulus/internal/agent"
	"github.com/dddpeter/limulus/cmd/limulus/internal/auth"
	"github.com/dddpeter/limulus/cmd/limulus/internal/cliui"
	configcmd "github.com/dddpeter/limulus/cmd/limulus/internal/config"
	"github.com/dddpeter/limulus/cmd/limulus/internal/cron"
	"github.com/dddpeter/limulus/cmd/limulus/internal/doctor"
	"github.com/dddpeter/limulus/cmd/limulus/internal/gateway"
	"github.com/dddpeter/limulus/cmd/limulus/internal/mcp"
	"github.com/dddpeter/limulus/cmd/limulus/internal/migrate"
	"github.com/dddpeter/limulus/cmd/limulus/internal/model"
	"github.com/dddpeter/limulus/cmd/limulus/internal/onboard"
	plugin "github.com/dddpeter/limulus/cmd/limulus/internal/plugin"
	"github.com/dddpeter/limulus/cmd/limulus/internal/skills"
	"github.com/dddpeter/limulus/cmd/limulus/internal/status"
	"github.com/dddpeter/limulus/cmd/limulus/internal/tui"
	"github.com/dddpeter/limulus/cmd/limulus/internal/version"
	"github.com/dddpeter/limulus/pkg/config"
	"github.com/dddpeter/limulus/pkg/updater"
)

var rootNoColor bool

// initTermuxSSL detects Termux environment and sets SSL_CERT_FILE if not already set.
// This fixes X509 certificate errors when running Limulus inside Termux or termux-chroot.
// See: https://github.com/dddpeter/limulus/issues/2944
func initTermuxSSL() {
	// Only applicable on Linux/Android
	if runtime.GOOS != "linux" && runtime.GOOS != "android" {
		return
	}

	// Skip if already set
	if os.Getenv("SSL_CERT_FILE") != "" {
		return
	}

	// Check for Termux prefix in PATH or HOME
	home := os.Getenv("HOME")
	path := os.Getenv("PATH")

	isTermux := strings.Contains(home, "com.termux") ||
		strings.Contains(path, "com.termux") ||
		strings.Contains(home, "/data/data/com.termux")

	if !isTermux {
		return
	}

	// Check common CA bundle locations in Termux
	caPaths := []string{
		"$PREFIX/etc/tls/cert.pem",
		os.Getenv("PREFIX") + "/etc/tls/cert.pem",
		"/data/data/com.termux/files/usr/etc/tls/cert.pem",
		"/usr/etc/tls/cert.pem",
	}

	for _, caPath := range caPaths {
		expanded := os.ExpandEnv(caPath)
		if _, err := os.Stat(expanded); err == nil {
			os.Setenv("SSL_CERT_FILE", expanded)
			return
		}
	}
}

func syncCliUIColor(root *cobra.Command) {
	no, _ := root.PersistentFlags().GetBool("no-color")
	cliui.Init(no || os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb")
}

// earlyColorDisabled matches lipgloss/banner behavior from env and argv before Cobra parses flags.
func earlyColorDisabled() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return true
	}
	for i := 1; i < len(os.Args); i++ {
		arg := os.Args[i]
		if arg == "--no-color" || arg == "--no-color=true" || arg == "--no-color=1" {
			return true
		}
	}
	return false
}

func NewLimulusCommand() *cobra.Command {
	short := fmt.Sprintf("%s Limulus — personal AI assistant", internal.Logo)
	long := fmt.Sprintf(`%s Limulus is a lightweight personal AI assistant.

Version: %s`, internal.Logo, config.FormatVersion())

	cmd := &cobra.Command{
		Use:   "limulus",
		Short: short,
		Long:  long,
		Example: `limulus version
limulus onboard
limulus --no-color status`,
		SilenceErrors: true,
		// Avoid plain UsageString() on stderr/stdout when a command fails; cliui
		// renders matching panels on stderr instead.
		SilenceUsage: true,
		PersistentPreRun: func(c *cobra.Command, _ []string) {
			syncCliUIColor(c.Root())
		},
	}

	cmd.PersistentFlags().BoolVar(&rootNoColor, "no-color", false,
		"Disable colors (boxed layout unchanged)")

	cmd.SetHelpFunc(func(c *cobra.Command, _ []string) {
		syncCliUIColor(c.Root())
		fmt.Fprint(c.OutOrStdout(), cliui.RenderCommandHelp(c))
	})

	cmd.AddCommand(
		configcmd.NewConfigCommand(),
		onboard.NewOnboardCommand(),
		agent.NewAgentCommand(),
		auth.NewAuthCommand(),
		gateway.NewGatewayCommand(),
		doctor.NewDoctorCommand(),
		status.NewStatusCommand(),
		cron.NewCronCommand(),
		mcp.NewMCPCommand(),
		migrate.NewMigrateCommand(),
		skills.NewSkillsCommand(),
		plugin.NewPluginCommand(),
		model.NewModelCommand(),
		tui.NewTUICommand(),
		updater.NewUpdateCommand("limulus"),
		version.NewVersionCommand(),
	)

	return cmd
}

const (
	colorBlue = "\033[1;38;2;62;93;185m"
	colorRed  = "\033[1;38;2;213;70;70m"
	banner    = "\r\n" +
		colorBlue + "██╗     ██╗███╗   ███╗██╗   ██╗" + colorRed + " ███████╗\n" +
		colorBlue + "██║     ██║████╗ ████║██║   ██║" + colorRed + "██╔════╝\n" +
		colorBlue + "██║     ██║██╔████╔██║██║   ██║" + colorRed + "███████╗\n" +
		colorBlue + "██║     ██║██║╚██╔╝██║██║   ██║" + colorRed + "╚════██║\n" +
		colorBlue + "███████╗██║██║ ╚═╝ ██║╚██████╔╝" + colorRed + "███████║\n" +
		colorBlue + "╚══════╝╚═╝╚═╝     ╚═╝ ╚═════╝ " + colorRed + " ╚══════╝\n " +
		"\033[0m\r\n"
	plainBanner = "\r\n" +
		"██╗     ██╗███╗   ███╗██╗   ██╗ ███████╗\n" +
		"██║     ██║████╗ ████║██║   ██║██╔════╝\n" +
		"██║     ██║██╔████╔██║██║   ██║███████╗\n" +
		"██║     ██║██║╚██╔╝██║██║   ██║╚════██║\n" +
		"███████╗██║██║ ╚═╝ ██║╚██████╔╝███████║\n" +
		"╚══════╝╚═╝╚═╝     ╚═╝ ╚═════╝  ╚══════╝\n " +
		"\r\n"
)

func main() {
	// Initialize Termux SSL certificate detection before anything else
	initTermuxSSL()

	cliui.Init(earlyColorDisabled())

	if earlyColorDisabled() {
		fmt.Print(plainBanner)
	} else {
		fmt.Printf("%s", banner)
	}

	tzEnv := os.Getenv("TZ")
	if tzEnv != "" {
		fmt.Println("TZ environment:", tzEnv)
		zoneinfoEnv := os.Getenv("ZONEINFO")
		fmt.Println("ZONEINFO environment:", zoneinfoEnv)
		loc, err := time.LoadLocation(tzEnv)
		if err != nil {
			fmt.Println("Error loading time zone:", err)
		} else {
			fmt.Println("Time zone loaded successfully:", loc)
			time.Local = loc //nolint:gosmopolitan // We intentionally set local timezone from TZ env
		}
	}

	cmd := NewLimulusCommand()
	last, err := cmd.ExecuteC()
	if err != nil {
		syncCliUIColor(cmd)
		fmt.Fprint(os.Stderr, cliui.FormatCLIError(err.Error(), last))
		os.Exit(1)
	}
}
