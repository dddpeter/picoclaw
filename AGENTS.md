# AGENTS.md — Agent 协作须知

本仓库（**limulus**）fork 自 [sipeed/picoclaw](https://github.com/sipeed/picoclaw)（remote `upstream`），2026-12-03 起全面更名：module `github.com/dddpeter/limulus`、二进制 `limulus`、配置目录 `~/.limulus`、env 键 `LIMULUS_*`。上游已停止维护，本仓库为唯一开发主线（`origin` remote 将随 GitHub 仓库改名指向 dddpeter/limulus）。**fork 的功能地图、行为差异见 `docs/design/fork-overview.zh.md`**，改代码前先读它；更名映射细则见其 §31。

## 仓库事实

- Go 项目，`go build ./...` 全量编译，`go test ./pkg/...` 全量测试（agent 套件约 70 秒）。
- 本 fork 独有的测试集中在：`/new` 与 `/switch` 的非阻塞语义、流式响应头超时、输出清理管线、低收益循环检测——同步上游后必须保证这些测试仍然通过。
- 文档以中文为主：`docs/guides/configuration.zh.md`（配置详解）、`docs/guides/openviking.md`（共享记忆）、`docs/design/`（设计文档：fork-overview、mimo-code-borrowing-analysis、steering-spec 等）。

## 本 fork 的关键行为差异（改动时不要"修"掉它们）

- turn 全程持有 agent 模型状态读锁（`runTurn`），因此**任何命令路径禁止无超时地拿该写锁**——用 TryLock + 降级提示（参考 `ResetModel` / `SwitchModel` 的实现）。
- `/new` 会重读磁盘配置并把模型重置为配置默认值；`/switch`、`/new` 在 turn 活跃时返回 busy 而非排队。
- ChatStream 走独立流式 Transport（响应头超时默认 90 秒）；改 `openai_compat` provider 时保留 `streamRoundTripper` 语义。
- exec 工具的 inline 输出经过清理管线（`pkg/tools/output_clean.go`），落盘保持原文**唯一例外是 API key 掩码**（2026-10-13 起：截断落盘的全文文件先过 `MaskAPIKeys`，否则"Full output: <path>"指回明文 key——不要按"落盘保持原文"修回去）；给清理管线加新规则时保持 never-worse 守门。
- `agents.defaults.loop_detection` 的 `enabled` 是 `*bool`，**未配置 = 开启**——不要改成值类型 bool，否则存量配置会静默关闭检测。
- **开放默认三件套**（2026-09-08 起，不要"加固"回去）：① `restrict_to_workspace` 默认 `false`；② 系统目录保护 `tools.protect_system_paths`（nil=开，`pkg/tools/fs/system_paths.go`，文件工具读写 OS 系统目录一律拒绝）；③ `defaultDenyPatterns` 是"毁灭性 + 系统目录写入"集（`$()`/管道/heredoc/sudo/kill/git push 等一般命令默认放行，windowsDenyPatterns 已删除）。模型流式 `ModelStreamingConfig.Enabled` 是 `*bool`（nil=开）。详见 fork-overview §同步注意事项。
- **会话级模型切换**（2026-11-18 起）：Web 聊天页的模型选择器**只对当前会话生效**，不写 `config.json`（`/switch` 改的是 agent 全局模型，影响所有会话；两者语义不同，不要混用）。实现见 `pkg/agent/session_model.go`，设计见 fork-overview §28。**锁纪律**：回合内只能用无锁的 `ts.effectiveContextWindow()`/`al.sessionBudgetWithOverride()`，回合外才用带 RLock 的 `al.SessionContextUsage()`/`al.SessionCompactionBudget()`——回合内调用带锁版本会嵌套 RLock，与 `Close()` 的阻塞写锁互锁。

## 部署链路（本机）

- systemd 用户服务 `limulus-launcher.service` → `/usr/bin/limulus-launcher -port 18800 -no-browser`（web UI）→ 拉起子进程 `/usr/bin/limulus gateway -E`。unit 内含飞书凭据等 `LIMULUS_*` 环境变量，改 env 键名时必须同步改 unit。
- 源码唯一真源：`/works/workspace/ai/picoclaw`（**计划改名 `…/limulus`，届时本节路径同步更新**）。构建部署一条龙：① `cd web/frontend && pnpm build:backend`（产出 `web/backend/dist` embed 源）→ ② `go build -o /tmp/limulus-new ./cmd/limulus && go build -o /tmp/limulus-launcher-new ./web/backend` → ③ 旧二进制备份（`/usr/bin/*.bak.<MMDD-HHMM>-pre-<hash>`）后 `sudo install -m 0755` 两者 → ④ `systemctl --user restart limulus-launcher.service`（launcher 会带起 gateway）。agent 沙箱内 sudo 写 /usr/bin 需 dangerouslyDisableSandbox（2026-09-07 实测 setuid 被剥）。
- 配置在 `~/.limulus/config.json`（version 3），workspace 在 `~/.limulus/workspace/`，日志在 `~/.limulus/logs/`。热重载 `gateway.hot_reload` 只在进程启动时读取；改默认模型后可用聊天命令 `/reload` 或重启服务。
- 排查运行时挂起：`kill -QUIT <pid>` 触发 goroutine dump（写入 `~/.limulus/logs/gateway_panic.log`），systemd 自动拉起服务。重启前用 `tail ~/.limulus/logs/gateway.log` 确认无活跃 turn（心跳 turn 约每几分钟一次，约 80 秒时长）。
- 验证锚点：gateway 直连健康端口 18790（`curl 127.0.0.1:18790/ready` 报 channels x/x running）；18800 /health 未认证 302 属正常（launcher-login）。
- **禁止给 limulus-launcher.service 加任何 sandbox 指令**（RestrictAddressFamilies / ReadWritePaths / ProtectSystem 等）——user 服务里 systemd 会以受限上下文应用它们，setuid 提权被永久禁用，agent 的所有 `sudo` 会报 "sudo must be owned by uid 0 and have the setuid bit set"（2026-09-07 实测）。unit 的 sandbox 段已全部移除，不要"加固"回去。
- cron 热重载（2026-09-13，fork）：网关内 cron 服务每分钟探测 jobs.json mtime，CLI 改动自动生效，**不再需要重启服务**；cron 表达式在 AddJob/UpdateJob 时校验（`cron.ValidateSchedule`），残缺表达式（如 "45 16"）现在会被**立即拒绝**。仍需注意：外部编辑写入期间网关恰好在保存任务状态时可能互斥失败（Windows rename 竞争），重要变更后可用 `/status` 或 `limulus cron list` 确认。

## 协作规范

- 提交信息用 conventional commits（`feat:`/`fix:`/`docs:`），中文内容允许出现在 body。
- push 需用户明确指令，不要自动推送。
- 技术文档：先调查后落笔，不写金额信息；更新已有文档前必须读完全文。
