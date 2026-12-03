package tui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	bubbletea "charm.land/bubbletea/v2"
	"github.com/google/uuid"
	"github.com/spf13/cobra"

	"github.com/dddpeter/limulus/cmd/limulus/internal"
	"github.com/dddpeter/limulus/pkg/config"
	"github.com/dddpeter/limulus/pkg/picoclient"
)

// defaultGatewayPort mirrors config defaults (pkg/config/defaults.go).
const defaultGatewayPort = 18790

type tuiOptions struct {
	GatewayURL string
	Token      string
	SessionID  string
	NewSession bool
	Fullscreen bool
}

// NewTUICommand builds the "limulus tui" subcommand: a terminal client for a
// running gateway (docs/design/tui-client-design.zh.md).
func NewTUICommand() *cobra.Command {
	opts := &tuiOptions{}
	cmd := &cobra.Command{
		Use:   "tui",
		Short: "在终端里连接运行中的网关聊天（Pico Protocol /pico/ws）",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runTUI(cmd.Context(), cmd, opts)
		},
	}
	cmd.Flags().StringVar(&opts.GatewayURL, "gateway-url", "",
		"网关 WS 端点（默认 ws://<gateway.host>:<gateway.port>/pico/ws，读 config.json）")
	cmd.Flags().StringVar(&opts.Token, "token", "",
		"pico 渠道 token（默认读 config.json channels.pico.token；仅调试用，会进 shell history）")
	cmd.Flags().StringVar(&opts.SessionID, "session", "",
		"pico 会话 ID（默认恢复上次会话）")
	cmd.Flags().BoolVar(&opts.NewSession, "new", false,
		"忽略已保存的会话，开一个全新会话")
	cmd.Flags().BoolVar(&opts.Fullscreen, "fullscreen", false,
		"备用屏全屏模式（应用内滚动；默认主屏滚动模式，对话沉淀进终端 scrollback）")
	return cmd
}

func runTUI(ctx context.Context, cmd *cobra.Command, opts *tuiOptions) error {
	token := opts.Token
	gatewayURL := opts.GatewayURL

	cfg, err := loadTUIConfig(opts)
	if err != nil {
		return err
	}
	if token == "" {
		token = picoTokenFromConfig(cfg)
		if token == "" {
			return errors.New("未找到 pico 渠道 token：请检查 config.json 的 channels.pico.token，或用 --token 指定")
		}
	}
	if gatewayURL == "" {
		gatewayURL = gatewayURLFromConfig(cfg)
	}
	if strings.HasPrefix(gatewayURL, "ws://") && !isLocalhostURL(gatewayURL) {
		fmt.Fprintln(cmd.ErrOrStderr(), "⚠ --gateway-url 使用明文 ws:// 连接非本机地址，token 将明文传输；生产环境建议 wss://")
	}

	sessionFile := sessionStorePath()
	sessionID := opts.SessionID
	if sessionID == "" && !opts.NewSession {
		sessionID = loadStoredSession(sessionFile)
	}
	if sessionID == "" {
		sessionID = uuid.NewString()
	}

	client := picoclient.New(picoclient.Config{
		URL:       gatewayURL,
		Token:     token,
		SessionID: sessionID,
	})
	client.Start(ctx)
	defer client.Stop()

	// Session history is read from the same workspace the gateway writes to
	// (same machine); best-effort — misses just leave an empty timeline.
	historyLoad := func(sid string) SessionHistory {
		if cfg == nil {
			return SessionHistory{}
		}
		return LoadSessionHistory(cfg, sid)
	}
	model := newAppModel(client, sessionFile, gatewayURL, config.FormatVersion(), historyLoad)
	model.setFullscreen(opts.Fullscreen)
	model.noColor = tuiColorDisabled(cmd)
	model.persistSession(sessionID)
	if cfg != nil {
		model.setDefaultModel(cfg.Agents.Defaults.ModelName)
	}
	program := bubbletea.NewProgram(model, bubbletea.WithContext(ctx))
	if _, runErr := program.Run(); runErr != nil {
		return fmt.Errorf("tui 运行失败: %w", runErr)
	}
	return nil
}

// loadTUIConfig also loads local history configuration when connection settings
// are explicit. A missing/broken config must not prevent a fully explicit
// connection to a remote gateway.
func loadTUIConfig(opts *tuiOptions) (*config.Config, error) {
	cfg, err := internal.LoadConfig()
	if err != nil {
		if opts.Token != "" && opts.GatewayURL != "" {
			return nil, nil
		}
		return nil, fmt.Errorf("读取配置失败（%v）；可改用 --gateway-url 与 --token 显式指定", err)
	}
	return cfg, nil
}

// configModels collects the model ids the :model picker offers: the default
// agent's primary + fallbacks, then every named agent's model, deduped
// (design §1 —— 模型目录不做服务端 API，客户端 config 即清单)。
func configModels(cfg *config.Config) []string {
	if cfg == nil {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	add(cfg.Agents.Defaults.ModelName)
	for _, fb := range cfg.Agents.Defaults.ModelFallbacks {
		add(fb)
	}
	for _, ag := range cfg.Agents.List {
		if ag.Model == nil {
			continue
		}
		add(ag.Model.Primary)
		for _, fb := range ag.Model.Fallbacks {
			add(fb)
		}
	}
	return out
}

func picoTokenFromConfig(cfg *config.Config) string {
	if cfg == nil || cfg.Channels == nil {
		return ""
	}
	bc, ok := cfg.Channels[config.ChannelPico]
	if !ok {
		return ""
	}
	decoded, err := bc.GetDecoded()
	if err != nil {
		return ""
	}
	ps, ok := decoded.(*config.PicoSettings)
	if !ok {
		return ""
	}
	return ps.Token.String()
}

func gatewayURLFromConfig(cfg *config.Config) string {
	host := strings.ToLower(strings.TrimSpace(cfg.Gateway.Host))
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	case "localhost", "[::1]", "::1":
		// Never dial "localhost": on some Windows sessions the system
		// resolver pushes the name to the LAN DNS (observed: "lookup
		// localhost on 192.168.123.1:53: no such host") and the dial dies
		// even though the gateway is bound to loopback. 127.0.0.1 skips
		// DNS entirely.
		host = "127.0.0.1"
	}
	port := cfg.Gateway.Port
	if port <= 0 {
		port = defaultGatewayPort
	}
	return "ws://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/pico/ws"
}

func isLocalhostURL(raw string) bool {
	u := strings.TrimPrefix(strings.TrimPrefix(raw, "wss://"), "ws://")
	host := u
	if i := strings.IndexByte(u, '/'); i >= 0 {
		host = u[:i]
	}
	if i := strings.IndexByte(host, '['); i >= 0 { // [::1]:port
		j := strings.IndexByte(host, ']')
		if j <= i {
			return false
		}
		host = host[i+1 : j]
	} else if i := strings.LastIndexByte(host, ':'); i >= 0 { // host:port
		host = host[:i]
	}
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// sessionStorePath keeps the last pico session id next to config.json so the
// TUI resumes where it left off. Only the id is stored, never the token.
func sessionStorePath() string {
	return filepath.Join(filepath.Dir(internal.GetConfigPath()), "tui_session")
}

func loadStoredSession(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	id := strings.TrimSpace(string(data))
	if id == "" || len(id) > 64 || strings.ContainsAny(id, " \t\r\n/\\") {
		return ""
	}
	return id
}
