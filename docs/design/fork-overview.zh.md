# Fork 功能地图（dddpeter/limulus）

> 本仓库 fork 自 [sipeed/picoclaw](https://github.com/sipeed/picoclaw)，在保留上游全部能力的基础上做了面向个人部署（飞书 IM + 中台网关模型 + systemd 用户服务）的定向增强。上游通过 `upstream` remote 跟踪，合并上游时本文档列出的文件是主要冲突面。
>
> 维护日期：2026-09-07（对应提交 `539c046f` 的 fork 状态；fork 领先上游 53 个自有提交、落后 0，上游 main 已停滞——合并方向为单往上 fork 里 merge 上游）
>
> **2026-12-03 项目更名**：仓库/模块/二进制/配置目录全面更名为 limulus（§31）。上游 sipeed/picoclaw 已完全停止维护，本仓库（dddpeter/limulus）为唯一开发主线，「同步上游注意事项」降级为历史参考。

## 功能块总览

| 功能块 | 起始提交 | 核心代码 | 文档 |
|---|---|---|---|
| 飞书 CardKit 流式卡片 | `9a99dcd4` | `pkg/channels/feishu/` | 本文 §1 |
| OpenViking 共享记忆 | `87850045` / `06d3aab5` | `pkg/agent/memory_*.go` | `docs/guides/openviking.md` |
| 命令增强（/new、/status） | `125b3287` | `pkg/commands/` | 本文 §3 |
| 工具输出处理 | `a5b71f89` / `3fce044b` | `pkg/tools/truncate.go`、`pkg/tools/output_clean.go` | 本文 §4 |
| 可靠性加固 | `9bab2b25`…`3fce044b` | `pkg/agent/turn_health.go` 等 | 本文 §5 |
| exec 安全加固 | `9cc5a3b1` | `pkg/tools/shell.go`、`pkg/config/config.go` | 本文 §6、`docs/security-exec-hardening.md` |
| 卡片停止按钮（已移除渲染） | `fc18f452` | `pkg/channels/feishu/` | 本文 §7 |
| Web launcher 主题 | `5d3ad431` | `web/frontend/src/index.css`、`web/frontend/src/hooks/use-theme.ts`、`web/frontend/src/components/theme-switcher.tsx` | 本文 §8 |
| 运维禁令 | `23b1275d` | `AGENTS.md` | 本文 §9 |
| 技能目录扩展与项目文档注入 | `<本次>` | `pkg/skills/loader.go`、`pkg/agent/project_docs.go` | 本文 §10 |
| cron 增强 + 自动化建议 + /learn | `<2026-09-13>` | `pkg/cron/service.go`、`pkg/cron/suggestions.go`、`pkg/cron/blueprints.go`、`pkg/tools/cron.go`、`pkg/evolution/cron_suggester.go`、`pkg/commands/cmd_cron.go`、`pkg/commands/cmd_learn.go` | 本文 §11、`docs/guides/configuration.zh.md` 定时任务/学习章节 |
| 会话标题两阶段生成 | `48bf141f` | `pkg/agent/session_title.go`、`pkg/memory/jsonl.go` | `docs/design/hermes-borrowing-analysis.zh.md` §二 |
| Turn 韧性（429/LLM 失败） | `<2026-09-09>` | `pkg/agent/pipeline_streaming.go`、`pkg/providers/error_classifier.go`、`pkg/providers/cooldown.go` | 本文 §5、`docs/design/turn-llm-failure-resilience.zh.md` |
| Windows exec 卡死与会话丢失三连修 | `<2026-09-11>` | `pkg/tools/shell.go`、`pkg/tools/shell_process_windows.go`、`pkg/agent/steering_abort.go` | 本文 §4、§5 |
| Web MCP 独立页面 | `<2026-09-13>` | `web/backend/api/mcp.go`、`pkg/health/server.go`、`pkg/agent/agent_mcp.go`、`web/frontend/src/components/mcp/` | `docs/design/web-mcp-page-design.zh.md` |
| 配置模板兼容（_comment + api_key 别名） | `<2026-09-14>` | `pkg/config/diagnostics.go`、`pkg/config/config.go`（四搜索 provider）、`config/config.example.json` | 本文 §5、同步注意事项 |
| 长任务执行优化四件套 | `<2026-09-18>` | `pkg/tools/shell.go`、`pkg/agent/agent.go`（runAgentLoop 续段）、`pkg/agent/restart_recovery.go`、`pkg/agent/progress_heartbeat.go` | `docs/design/long-task-execution.zh.md`、本文 §12 |
| 长任务第二批改进 | `<2026-09-18 晚>` | 同上 + `pkg/channels/feishu/feishu_stream_card.go`（面板 header 续段标识） | 同上 §8.2（第二批：多代理扫描/心跳节流+降级/续段标识/默认超时 120s） |
| 长任务第三批：卡死三层防护 | `<2026-09-20>` | `pkg/agent/progress_heartbeat.go`（stall watchdog）、`pkg/channels/pico/protocol.go`+`pico.go`（progress_note kind）、`web/frontend/src/features/chat/use-turn-stall.ts`（前端卡死横幅） | 本文 §12、`docs/design/long-task-execution.zh.md` §9 |
| 文件工具 Windows 兼容性 | `<2026-09-19>` | `pkg/tools/fs/text_compat.go`、`pkg/tools/fs/encoding.go`、`pkg/tools/fs/windows_names_*.go`、`pkg/fileutil/rename*.go` | 本文 §13 |
| 回合尾压缩异步化（A+C） | `<2026-09-19>` | `pkg/agent/compact_schedule.go`、`pkg/agent/pipeline_finalize.go`、`pkg/agent/pipeline_execute.go`、`pkg/seahorse/short_constants.go` | 本文 §14 |
| LSP 诊断与源码修复 | `<2026-09-19>` | `pkg/lsp/`（client/pool/position/edits/fakeserver）、`pkg/tools/lsp*.go`、`pkg/config/lsp.go` | 本文 §15、`docs/design/lsp-support-design.zh.md` |
| 飞书流式卡片 bug 修复五件套 | `<2026-10-04>` | `pkg/channels/feishu/`、`pkg/channels/interfaces.go`、`pkg/channels/manager.go`、`pkg/agent/progress_heartbeat.go`、`pkg/bus` | 本文 §18、`docs/design/2026-10-04-feishu-streaming-card-bug-review.zh.md` |
| TUI 终端客户端（网关客户端型） | `<2026-10-04>` | `pkg/picoclient/`、`cmd/limulus/internal/tui/`、`cmd/limulus/main.go` | 本文 §19、`docs/design/tui-client-design.zh.md` |
| 工具调用学舌根治链 | `<2026-10-05>` | `pkg/agent/context_seahorse.go`、`pkg/agent/tool_parrot_filter.go`、`pkg/agent/pipeline_llm.go`、`pkg/seahorse/marker_sanitize.go` | 本文 §21 |
| 品牌层重设计（Limulus · 鲎） | `<2026-10-05>` | `pkg/env.go`、`web/frontend/public/`、`web/backend/icon.*`、`scripts/gen_brand_icons.ps1`、`assets/brand/` | 本文 §22 |
| agentscope-go 借鉴四件套 | `<2026-10-05>` | `pkg/agent/approval_hook.go`、`pkg/agent/compact_context_tool.go`、`pkg/tools/output_budget.go`、`pkg/agent/agent_media.go`、`pkg/config/config.go` | 本文 §23、`docs/design/agentscope-go-borrowing-analysis.zh.md` |
| 按模型上下文窗口（context_window） | `<2026-10-08>` | `pkg/config/config.go`（ModelConfig.ContextWindow）、`pkg/agent/instance.go`（min 解析 + liveCompactionBudget）、`pkg/agent/agent_command.go`（swap 跟随） | 本文 §24、`docs/guides/configuration.zh.md`「按模型上下文窗口」 |
| Octop 借鉴七件套 | `<2026-10-12>` | `pkg/tokenizer/estimator.go`（CJK 感知估算）、`pkg/agent/approval_hook.go`（拒绝带理由+策略三档）、`pkg/commands/cmd_compact.go`+`pkg/agent/manual_compact.go`（/compact）、`pkg/agent/context_usage.go`（分段计量）、`pkg/agent/tool_defer.go`（渐进工具加载）、`pkg/agent/turn_active.go`+`pkg/channels/pico`（turn_status 重连信号）、`pkg/agent/ask_user.go`（ask_user 问询）、`pkg/tools/shell.go`+`output_clean.go`（deny 补丁+API key 掩码） | 本文 §25、`docs/design/octop-borrowing-analysis.zh.md` |
| Trae 借鉴（seq 补发/入站幂等/工作区快照） | `<2026-11-07/08>` | `pkg/channels/pico/seq.go`+`idempotency.go`（出站 seq 补发+入站幂等）、`pkg/snapshot/`+`pkg/agent/checkpoint_hook.go`+`agent_revert.go`+`pkg/commands/cmd_revert.go`+`web/backend/api/session_versions.go`（工作区快照与 /revert） | 本文 §27、`docs/guides/configuration.zh.md`「工作区快照与撤销」 |
| 会话级模型切换（只对本会话生效，不改配置文件） | `<2026-11-18>` | `pkg/agent/session_model.go`（会话模型注册表+每回合解析）、`pkg/agent/pipeline_setup.go`+`turn_state.go`（窗口读取收口）、`pkg/channels/pico/pico_session_model.go`+`pkg/gateway/pico_session_model.go`（端点）、`web/frontend/src/api/session-model.ts`+`hooks/use-session-model.ts`（前端） | 本文 §28 |

## 1. 飞书 CardKit v2 流式卡片

用飞书卡片（CardKit v2）承载 agent 回复的流式渲染，替代纯文本回复：

- 过程面板：工具调用步骤、**平铺推理轮次**（2026-09-19 对齐 hermes `_round_fragment`：绿 ✓ 标题 + 缩进正文直接可读，不再是嵌套折叠面板，点开外层面板一次即可读全部轮次）、kind 着色图标、动态状态行、**流式展开/封卡收起**（初始卡与刷新卡重申 `expanded=true`，推理文字直接可见地流动；封卡重置 `expanded=false`，代价是流式期间手动收起会被下一次刷新重新展开）；满载（20 轮+20 工具 ≈ 207 tag objects > 195 阈值）时 `enforceFeishuElementLimit` 从最老条目裁起并显示折叠提示；工具输出以行内代码渲染以控制卡片体积。测试锚点：`TestFeishuReasoningRoundsRenderFlat`、`TestFeishuPanelExpandedWhileStreaming`、`TestFeishuPanelElementBudgetUnderCaps`（钉住安全网裁剪后的真实状态）。
- **行为对齐 hermes-lark-streaming**（`539c046f`，2026-09-07）：①面板条目按事件到达序**时间线交错**渲染（R→T→R→T），不按类型分组；②面板标题始终显示**裁剪前的实际总数**（含运行中条目），超 20 上限不缩水，标题耗时 = 推理 + 工具之和；③工具执行中显示 `⏳ …（运行中）` amber 条目（`bus.ToolStep.Running`，pipeline 执行前发布，完成即替换）。配套修复：`streamingChunkPublisher` 放行无工具名的 KindText 归档步骤（`280ffb8a` 的"本轮说明"此前被空名门禁拦截，从未到达面板）。测试锚点：`TestFeishuPanelTimelineInterleave`、`TestFeishuPanelHeaderShowsActualTotals`、`TestFeishuPanelRunningTool`、`TestStreamerRunningToolStepLifecycle`、`TestAppendToolStepAllowsUnnamedTextArchives`。
- 打字机效果跨面板刷新保持存活；中止/取消时显示原因（cancel reason）与 steering 通知；turn 在 LLM 调用中被中止时流式卡片保持可达。
- **中途说明追加式呈现**：带工具调用的迭代，其正文在管线归档（`KindText` 步骤，`ExecuteTools` 入口）时被钉为答案区上方一行灰字（空白折叠为单行、200 字截断、只保留最近 5 行，`feishuStreamState.Narration`），下一轮在轨迹下方继续打字，不再整块覆盖；封卡后「灰字轨迹 + 最终答案」一起保留，卡片摘要只取最终答案；面板里的「💬 本轮说明」归档不变。管线零改动。测试锚点：`TestNarrationLinesAppendAboveLiveAnswer`、`TestNarrationLineCaps`、`TestNarrationTrailSurvivesCancel`。
- **流式模式超时韧性（200850）**：回合长时间无元素写入（如长工具运行）时飞书会服务端自动关闭流式模式，元素写入随即报 `card streaming timeout`。处理顺序：按官方补救用 settings 接口重开 `streaming_mode=true` 并重试一次；重开失败则降级为全卡更新（config 换 `update_multi`，不再带流式 config），**绝不因失去打字机而失败整个 LLM 调用**（此前的故障形态：长阻塞后续流失败直接报 "LLM call failed after retries"）。测试锚点：`TestUpdateRecoversFromStreamingTimeout*`、`TestUpdateDegradesWhenReopenFails`、`TestDegradedUpdateSkipsElementWrites`、`TestFinalizeSkipsCloseWhenDegraded`。
- 细节加固：rune 安全截断、无效图片 key 清洗（规避 CardKit 200570）、CardKit 调用次数上限。

相关提交：`9a99dcd4`、`e9e656cd`、`009fec8f`、`7b8f21d9`、`b0ba0c49`、`8f31514a`、`1150de27`、`ac9be327`、`d9d113b5`、`7338eac0` 等。

## 2. OpenViking 共享记忆

三阶段接入 OpenViking 记忆服务（详见 `docs/guides/openviking.md`）：

- 阶段 0：OpenViking 的 streamable-HTTP `/mcp` 端点接入 `tools.mcp.servers`，模型获得 `mcp_openviking_*` 工具。
- 阶段 1（recall）：turn 开始时以用户消息为查询调用记忆服务 `search` 工具，命中内容注入系统提示词记忆槽（`memory.recall` 配置）。
- 阶段 2（commit）：完成的 turn（用户消息 + 最终答复）推送到记忆服务 `remember` 工具，异步蒸馏为长期记忆（`memory.commit` 配置）。

相关提交：`87850045`（recall）、`06d3aab5`（commit）、`0f88fa1b`（评审修复）。

## 3. 命令增强与语义差异

- `/new`（`125b3287` + `9bab2b25` + `d349a638`；**2026-09-12 改为归档轮换**）：开新会话——把当前对话**归档**为独立会话（历史/摘要/标题/scope 元数据迁入新归档 key，`pkg/agent/session_rotate.go`），活会话原地清空并清掉标题（下轮重新起名），模型重置为**配置文件里当前定义的默认模型**（重新读取磁盘配置，优先级 AGENT.md frontmatter > agents.list > defaults）。回复中携带归档提示与当前模型名；空会话无可归档时跳过归档。`/clear` 仍是纯清空（`Runtime.ClearHistory`），`/new` 走 `Runtime.NewSession`（nil 时回退 ClearHistory）。
- `/status`（`125b3287`）：运行状态总览（版本、模型、通道、活跃任务）。
- **Busy 语义**（`d349a638` / `03471ee6`）：`/switch model` 与 `/new` 的模型重置在 turn 活跃期间**不排队等待**，通过 TryLock 立即返回 skipped 提示。设计动机：turn 全程持有模型状态读锁，阻塞式写锁会在 LLM 调用挂起时死锁命令。
- 未促使内容处理（`8e077180`）：agent 对未被提示的内容做实质性分析而非简单确认。

## 4. 工具输出处理（inline 送模型路径）

- 结构化 head/tail 截断（`a5b71f89`）：超限输出保头保尾并附明确提示，完整原文落盘供模型回读。
- inline 清理管线（`3fce044b`，借鉴 MiMo-Code token-efficient 设计）：进度条折叠（`\r` 重绘只留末帧）→ ANSI 转义剥离 → 超长行压缩（>500 字符压为头部 160 字符 + 省略提示）；never-worse 守门（清理不缩小即回吐原文）；命令含 `--json` / `-o json` / `| tee` / `# nofilter` 时整路放行。**落盘与截断提示措辞不受影响**。
- **CRLF 行尾修复（2026-09-11）**：进度条折叠此前把行尾 `\r`（Windows CRLF 行尾）也当重绘、只保留"最后一个 `\r` 之后的内容"（=空），Windows 下命令输出几乎全部被清成空行。现先剥离行尾 CR 再匹配行中重绘。测试锚点：`TestCleanCommandOutput_PreservesCRLFLineContent`。
- 背景调研与取舍：`docs/design/mimo-code-borrowing-analysis.zh.md`。
- **出口预算兼底（2026-09-21，架构体检第 4 项）**：`pkg/tools/output_budget.go` 的 `ApplyOutputBudget` 在 registry 同步出口（`ExecuteWithContext` normalize 之后）与 async 回调（`pipeline_execute_loop.go`）两条路对 `ForLLM` 施加最后兼底截断（保尾 + UTF-8 边界安全 + `[output truncated: kept the last N of M bytes]` 提示），配置 `tools.max_tool_output_bytes`（0=默认 128KB，负=无限；默认刻意高于 read_file 64KB/shell 50KB，内置工具永不触发、无双层提示，纯拀 MCP/第三方无预算输出）。ForUser 不动（走聊天侧不进上下文）。同批：`ExecuteWithContext` 的 Info 级全量 args 改 200 字预览（shell 命令带 token 落盘问题）。测试锚点：`TestApplyOutputBudget_*`、`TestExecuteWithContext_AppliesOutputBudget`。

## 5. 可靠性加固

- 流式响应头超时（`03471ee6`）：ChatStream 使用克隆 Transport 并设 `ResponseHeaderTimeout`（默认 90 秒，`WithStreamResponseHeaderTimeout` 可覆盖），覆盖"请求发出→等响应头"这个原本无超时的窗口——中台网关挂起时 turn 不会再永久卡死。
- 低收益循环检测（`3fce044b`，借鉴 MiMo-Code Try-Best 最小版）：per-turn 检测两类信号——`bash_retry`（归一化后同一命令连续失败且输出无变化，默认 3 次）与 `edit_streak`（连续编辑类调用无其他动作穿插，默认 4 次）。命中后在工具结果前注入重规划警示，**不终止 turn**；检测器随即重置。配置见 `agents.defaults.loop_detection`（`enabled` 未配置视为开启）。
- LLM 重试与摘要加固：`4c0640c8`（工具摘要 + light model + fail-fast 重试）、`af8975b2`（工具循环加固）。
- **Turn 韧性（429 风暴与 LLM 失败处理，2026-09-09，详见 `docs/design/turn-llm-failure-resilience.zh.md`）**：
  - **流式失败保卡承接（对齐 hermes-lark-streaming）**：ChatStream 出字前失败（429 等）不再封"已中断"卡，卡片保持存活，fallback 链的答案在 finalize 时写入同一张卡；纯文本消息只是卡片 finalize 也失败时的最后兜底。turn 内一次流式失败后 sticky 降级（后续迭代不再试流式）；流式首跳前检查主候选冷却，限流模型直接跳过。
  - **回合失败必通知**：fallback 链打穿、turn 以 error 结束时向用户发"⚠ 模型调用失败，本轮已中止：<原因>"，不再沉默；可见输出后的流式失败不重复通知（卡片已说明）。
  - **feishu 空卡删除**：从未展示内容的流式卡在取消时删消息而非封中断标记。
  - **Retry-After 尊重**：`HTTPError`/`FailoverError` 携带 429 响应的 `Retry-After`（解析上限 10 分钟），冷却取 `max(指数退避, hint)`——候选不会被早于服务器允许的时间重试。
  - **冷却耗尽旁路 + 总开关（2026-09-19）**：`pkg/providers/fallback.go` 的 `executeCandidates` 增加耗尽旁路——全部候选仅因冷却被跳过时，强制尝试剩余冷却时间最短的候选一次（成功即 MarkSuccess 清冷却，失败按常规记失败并返回 exhausted），冷却只用于优选健康候选、不再把仅剩选择全部堵死（旧行为：聚合网关瞬时抖动把全部候选打入冷却 → 冷却窗口内后续回合直接 "all N candidates unavailable" 判死）。配套 `agents.defaults.cooldown_enabled`（`*bool`，省略=开，`EffectiveCooldownEnabled`）可整体关闭冷却（`CooldownTracker.SetEnabled`，agent_init/ReloadProviderAndConfig 两处装配）。测试锚点：`TestFallback_AllInCooldown*`、`TestExecuteCandidateRecordsCooldownRemaining`（已改为旁路语义）、`TestCooldown_DisabledNeverBlocks`、`TestAgentDefaults_EffectiveCooldownEnabled`。
  - **配额错误归 Billing**：`exceeded your current quota`/`quota exceeded`/`usage limit`/`insufficient_quota`/`out of budget` 等**账户级配额耗尽**从 RateLimit（1min 冷却反复撞）迁到 Billing（5h 起长冷却，快速 failover 换渠道）；`rpm/tpm exhausted` 等明确按分钟限流的保持 RateLimit；429 状态码 + 配额语义 body 时消息语义优先。
- **Windows exec 卡死与会话丢失三连修（2026-09-11，agent-browser 验证事故驱动）**：
  - **exec 层有界 io 等待**（`pkg/tools/shell.go` `runSync`）：`cmd.WaitDelay = execIOWaitDelay`（5s）+ 识别 `exec.ErrWaitDelay`——进程退出/被杀后输出管道最多再等 5 秒即放弃并返回已收集输出。消灭两处挂死：①`/stop` 取消（或超时击杀）后 `err = <-done` 无界等待（buffer stdout 下 `cmd.Wait` 要等管道 EOF，Windows 需所有继承写句柄的进程退出，taskkill /T 的 PPID 走查够不着孤儿）；②命令正常退出但长驻子进程（daemon/浏览器）持有管道导致 exec 假挂到子进程死——现以"成功 + 附注"及时返回。
  - **Windows Job Object 整树击杀**（`pkg/tools/shell_process_windows.go`）：启动后 `trackProcessTree` 把命令挂进 job（**不带** KILL_ON_JOB_CLOSE），`terminateProcessTree` 优先 `TerminateJobObject` 一次杀全树（不依赖 PPID 链），失败降级 taskkill；正常完成 `releaseProcessTree` 只关句柄，**有意存活的 daemon 不被误杀**。挂 job 失败为非致命（保留 taskkill 路径）。
  - **HardAbort 看门狗**（`pkg/agent/steering_abort.go` `watchHardAbortUnwind`）：abort 后宽限 `hardAbortUnwindGrace`（10s，包级 var）等 turn goroutine 自行收尾，超时强制 `releaseSessionTurnState` + zombie 日志——turn 卡死在任何工具/钩子上时会话不再永久 busy（此前唯一恢复手段是重启网关）。
  - **/stop 语义：回滚抹除 → 封口保留**：旧 HardAbort 回滚 `SetHistory(history[:initialHistoryLength])` 对新会话（起点 0）等于把 JSONL 整文件重写为空（实测 0 字节文件 + meta count=0，重启后"会话记录丢失"）；现 `sealDanglingToolCalls` 给末尾悬空 tool_calls 补合成结果（`abortedToolResultNote`），历史对下次请求有效且记录保留。`TestHardAbortSessionRollback`/`TestHardAbortOrderOfOperations` 已改为断言新语义。
  - **评审加固（同日）**：中止语义统一——`abortTurn` 同样走封口（旧 `restoreSession` 按 turn 前快照整段回滚，快照在用户消息落盘前捕获，**响应式 /stop（流式中按停止）依然清空新会话**）；看门狗强制释放时置 `zombieReleased`，迟到解退的 turn 跳过一切会话写入（防清掉新 turn 的记录）；ExecuteTools 全部工具消息落盘点（主结果/hook 供结果/deny/skip 共 8 处）加 hardAbort 守卫——封口后迟到的真实结果不再落盘，避免同 tool_call_id 出现双 tool 消息使下次请求 400；restore point 机制（captureRestorePoint/refreshRestorePointFromSession/restoreSession）整体删除。
  - 测试锚点：`TestShellTool_CancelReturnsDespiteOrphanedPipeHolder`、`TestShellTool_DaemonHoldingPipesReturnsPromptly`（tools，Windows-only）；`TestSealDanglingToolCalls`、`TestHardAbort_ForceReleasesWedgedTurnRegistration`、`TestRunTurn_HardAbortDuringLLMCall_PreservesHistory`、`TestZombieTurn_LateUnwindPreservesNewTurnHistory`、`TestRunTurn_HardAbortMidTool_LateResultNotDuplicated`、`TestAgentLoop_InterruptHard_SealsAndPreservesSession`（agent）。
- **首次安装配置模板兼容（2026-09-14）**：上游示例模板 `config.example.json` 自带 `_comment` 键和单数 `api_key` 字段，但结构体均不认识——首次安装照模板填配置即被严格加载拒绝（网关启动失败 + web 端 "Failed to load config"），宽松路径则静默丢弃密钥。fork 三连修：① 未知字段诊断白名单 `_comment`（`pkg/config/diagnostics.go` `collectUnknownJSONFields`，仅跳过不报错；decoder 本就忽略，下次保存自然消失，真实拼写错误仍拒收）；② brave/tavily/kagi/perplexity 的 `LegacyAPIKey`（`json:"api_key"`）字段 + 自定义 `UnmarshalJSON` 折叠进 `APIKeys`（`api_keys` 优先；SecureString `IsZero` 在 JSON 上下文恒真，序列化永不回写）；③ 模板清洗（删冗余单数 `api_key`，tavily 改 `api_keys`）。`TestExampleTemplateLoadsStrict` 钉死模板必须过严格加载，`TestWebSearchLegacyAPIKeyAliasFold` 钉住别名语义。
- **MiniMax 工具调用泄漏清洗（2026-09-24，飞书流式卡片乱码事故驱动）**：MiniMax 模型侧已知缺陷（上游 trackers：`MiniMax-AI/MiniMax-M3#31`、`vllm#51073`、openclaw PR #126307）——上游工具调用解析偶发失败时，原生 XML 标记连同编码边界 token `]<]minimax[>[` 一起泄漏进 `delta.content`（如 `PYEOF]<]minimax[>[</command>]<]minimax[>[</invoke>]<]minimax[>[</tool_call>`），参数体还可能携带密钥（本次事故把 hqai key 推上了飞书卡片）。fork 修复：`pkg/providers/openai_compat/minimax_clean.go` 的 `sanitizeMinimaxToolLeak`——**证据触发而非模型名门控**（文本含边界 token 才动手，其他 provider 永不受影响）：删全部边界 token；若删后文本以裸闭合标签链结尾，则从最外层开标签（`<tool_call>`/`<minimax:tool_call`，退化到 `<invoke`/seahorse 历史格式学舌 `[tool_use: `）整块截断——参数体不留在可见文本里。挂载点：流式 onChunk 累积帧（`parseStreamResponse` 两处）+ 流式最终 Content + 非流式 `Chat` 出口（`splitInlineThink` 后），清洗发生时 WarnCF 记录 orig/clean 长度。代码围栏不豁免（引用泄漏原文的场景远比泄漏本身罕见）。测试锚点：`TestSanitizeMinimaxToolLeak*`、`TestProviderChatStream_StripsMinimaxToolLeak`（边界 token 跨 delta 拆开仍净）、`TestProviderChat_StripsMinimaxToolLeak`。

## 6. exec 安全加固（custom-only 拦截模式）

上游逻辑：`enable_deny_patterns=false` 时 `custom_deny_patterns` 完全不加载，自定义拦截规则形同虚设；而内置默认规则拦截面太大（`sudo`、`git push`、`kill`、`rm -rf`、`apt install` 等日常命令全部在列），不适合个人部署直接启用。

- 新增独立开关 `tools.exec.enable_custom_deny_patterns`（`9cc5a3b1`，默认 `false`，向后兼容）：`enable_deny_patterns=false` 且该开关为 `true` 时，**只加载** `custom_deny_patterns`，不加载内置默认规则。
- `enable_deny_patterns=true` 时行为与上游完全一致（默认 + 自定义都加载），新开关无额外作用。
- 测试锚点：`TestShellTool_CustomDenyOnly*`、`TestShellTool_CustomDenyInactive*`（同步上游后必须通过）。
- 设计与部署细节：`docs/security-exec-hardening.md`。

## 7. 卡片停止按钮（已移除渲染，回调保留）

流式卡片（初始卡与刷新卡）曾带「⏹ 停止」按钮，点击即停当前回合（`fc18f452`，2026-09-07；1:2 分栏收窄 `46ffec17`）。**2026-09-09 按用户要求移除按钮渲染**（视觉干扰）：`buildFeishuStreamingCard`/`buildFeishuRefreshCard` 不再输出按钮元素（两函数的 chatID 参数随之删除）。

- **回调 handler 保留**（`feishu_stream.go` `handleCardAction` + `feishuStopCmd`）：移除前已送达聊天的历史流式卡仍带按钮，点击后 allowlist 校验、/stop 合成、toast 反馈的链路照常工作；注释已注明渲染移除。
- 停止能力不受影响：`/stop` 命令与 turn 中止路径完整保留。
- 回调链路要点（schema 2.0 不支持旧 `action` 标签，错误码 200861；按钮必须是独立 `button` 元素 + `behaviors` 回调）如未来恢复按钮渲染仍是硬约束。
- 测试锚点：`TestStreamingCardsOmitStopButton`（钉住"不带按钮"）、`TestHandleCardActionStop*`（回调链路）。
- 后续候选：报告翻页。（危险命令「批准/拒绝」审批门禁曾于 `cf9731fc` 实现后按用户决定整体移除，含配置项 `tools.exec.approval_patterns`；如需恢复查该提交。）

## 8. Web launcher 主题（五套命名主题）

演变：`5d3ad431`..`24ee54f8`（2026-09-07）深空紫青科技风 → `30bc9da6` 暖琥珀极光改版 → `31ed68fc`（2026-09-13）**五套命名主题**（参考 metacubexd 的调色板切换模型，适配本仓库 shadcn/Tailwind v4 变量体系）：

- **机制**：`<html data-theme="...">` 属性驱动完整 shadcn 变量组（含 aurora 背景、chart 5 色、sidebar 全家）；深色主题同时保留 `.dark` 类，`dark:` 变体与 highlight.js 联动（`use-highlight-theme.ts` 读类名）不受影响。命名主题块声明在 `.dark` 之后，靠同特异性后者胜出完成覆盖。
- **主题清单**：`light` 浅色 / `dark` 深色（默认）/ `ocean` 海洋（青蓝深色）/ `forest` 森林（翠绿深色）/ `sakura` 樱花（粉调浅色）。
- **渐变变量化**：`.bg-primary` 与激活侧栏项渐变里的琥珀混入色抽为 `--primary-glow/deep/alt`，各主题独立覆盖，避免新主题主按钮残留琥珀渐变。
- **切换 UI**：`ThemeSwitcher` 组件（调色板按钮 + 色板圆点下拉），替换 `app-header` 与 launcher 登录/设置页的日/月切换按钮；localStorage `theme` 键不变，旧值 `light`/`dark` 仍是合法主题 id，存量用户无感。
- **防闪烁**：`index.html` 内联引导脚本在首帧前恢复存储的主题（id 集合与 `use-theme.ts` 保持同步，改主题清单时两处都要动）。
- i18n 五个 locale 的 `theme.*` 标签。

## 9. 运维禁令（AGENTS.md）

`23b1275d` 增补两条 2026-09-07 实测得出的禁令，agent 与维护者都需遵守：

- **禁止给 `limulus.service` 加任何 sandbox 指令**（RestrictAddressFamilies / ReadWritePaths / ProtectSystem 等）——user 服务里 systemd 会以受限上下文应用它们，setuid 提权被永久禁用，agent 的所有 `sudo` 会报 `sudo must be owned by uid 0 and have the setuid bit set`。unit 的 sandbox 段已全部移除，不要「加固」回去。
- **`limulus cron add/remove`（CLI）只写 jobs.json，运行中的网关不感知**（启动时才读）——改完必须重启服务；另外 cron 表达式必须 5 字段，残缺表达式（如 `45 16`）会被静默接受但永不匹配。

## 10. 技能目录扩展与项目文档注入

面向"把 workspace 当项目根"的个人部署形态，三项自动上下文增强（2026-09-07）：

- **技能根目录扩到五级**（`pkg/skills/loader.go`）：`<ws>/skills`（source=workspace）> `<ws>/.skills`（source=project，手工维护）> `~/.limulus/skills`（global）> `~/.agents/skills`（global，**跨工具约定目录**，跟随 `os.UserHomeDir` 而非 `LIMULUS_HOME`）> 内置。`NewSkillsLoader` 签名不变（6 处调用方零改动），根目录派生收敛到 `skills.ResolveSkillRoots`；同名首见者胜。description 超 1024 字节截断而非丢弃技能（跨工具技能描述普遍很长）。identity 提示与提示缓存失效（`SkillRoots`）自动跟随。
- **技能根目录只读放行**（`pkg/agent/instance.go` `appendSkillRootReadPatterns`）：restrict 模式下工作区外的技能根自动加入 allow-read 前缀模式（复用 media 临时目录的写法），模型能 `read_file` 目录给出的 `SKILL.md` 路径；只放开读。
- **对齐 Agent Skills 规范/pi 的两点**（参考 earendil-works/pi `packages/coding-agent/src/core/skills.ts`）：① frontmatter `disable-model-invocation: true` 的技能照常加载（`/use` 显式调用可用）但不进模型可见目录（`BuildSkillsSummary` 与 allow-list 两条路径都过滤）；② 技能提示加一句"技能内相对路径按技能目录（SKILL.md 的父目录）解析为绝对路径"，解决 `references/` 子文件读不到的问题。
- **项目文档注入**（`pkg/agent/project_docs.go`）：`agents.defaults.project_docs`（默认 `AGENTS.md/README.md/CLAUDE.md`，空数组关闭）列出的工作区根目录文档注入系统提示词——新槽位 `project_docs`（优先级 890，紧跟 workspace 900）、来源 `workspace.project_docs`。单文件 6000B / 整段 12000B 截断；只认裸文件名，bootstrap 文件（AGENT/SOUL/USER/IDENTITY.md）排除；**AGENT.md 缺失时 AGENTS.md 已是旧版 agent 定义，跳过防重复注入**；路径进 `sourcePaths()` 走 mtime 热失效。经 `NewContextBuilder(...).WithProjectDocs(...)` 接线。
- 测试锚点：`TestListSkillsProjectDotSkillsDir`、`TestListSkillsHomeDotAgentsDir`、`TestListSkillsClampsLongDescription`、`TestSkillRootsTrimsWhitespaceAndDedups`（更新）、`TestProjectDocs*`、`TestAppendSkillRootReadPatternsAllowsOutsideRoots`；`pkg/skills` 与 `web/backend/api` 测试用 `TestMain`/setup helper 隔离 HOME+USERPROFILE，防止开发者真实的 `~/.agents/skills` 泄入断言。
- 配置文档：`docs/guides/configuration.zh.md` 的"技能来源"与"项目文档注入"两节。

## 11. cron 增强 + 自动化建议 + /learn（2026-09-13，借鉴 hermes-agent 第二/三梯队）

对应调研文档：`docs/design/hermes-borrowing-analysis.zh.md`（第一梯队=evolution 打开；本节=第二/三梯队落地）。四块能力全部可选、不影响上游默认行为：

- **cron 热重载**：`CronService.runLoop` 每次迭代探测 jobs.json mtime（`reloadStoreIfChanged`），外部 CLI 写入自动生效；sleep 上限 `storePollInterval`（包级 var，默认 1 分钟）。配套修复：`checkJobs` 只在有 due job 时落盘（原实现每 tick 无条件 save，既烧 flash 又会在高频轮询下用旧内存态覆盖外部编辑——Windows 下 rename 竞争实测复现）。`loadStore`/`saveStoreUnsafe` 维护 `storeMod` 防自身写入误触发。
- **表达式校验**：`cron.ValidateSchedule`（包级函数）在 `AddJob`/`UpdateJob`（schedule 变更时才校验，存量坏 job 不被无关改名押持）拒绝残缺 cron 表达式/过去时间/非法 kind；工具与 CLI 两条路径同时受益。`UpdateJob` 仅在 schedule 实际变化时校验，防存量坏表达式押持无关更新。
- **唤醒门 + 蓝图 + 建议**（`pkg/tools/cron.go`）：payload 新增 `script`（预执行脚本 + `wakeAgent` 唤醒门，fail-open，解析在 `parseWakeGate`；执行复用 exec 工具，与 `command` 同一套 GHSA 通道安全约束）；`action=blueprints` 与 `blueprint`/`blueprint_values` 参数（目录在 `pkg/cron/blueprints.go`，槽位校验+模板展开，让用户永不写 cron 表达式）；`action=suggestions`/`accept_suggestion`/`dismiss_suggestion`（存储在 `pkg/cron/suggestions.go`：pending 上限 5、总上限 100、dedup key 永久门锁、atomic 0600）。**consent-first：建议绝不自动建任务**。
- **evolution → 建议**：`Runtime.CronSuggester`（可选接口）挂入冷路径 pattern 聚类后，`LLMCronSuggester` 对合格模式（EventCount ≥ min_task_count 且成功率达标、有摘要）逐个提议；单个失败不断链。配置门 `evolution.suggestions_enabled`（`*bool`，nil=mode≥draft 开启）。bridge 按 workspace 惰性解析 suggestion store（`cron.NewSuggestionManager(filepath.Join(workspace,"cron","jobs.json"))`）。
- **/cron 命令**（`pkg/commands/cmd_cron.go`）：list/suggest/accept/dismiss/blueprint 子命令；Runtime 新增 `CronJobs`/`CronSuggestions`/`AcceptCronSuggestion`/`DismissCronSuggestion` 回调，`agent_command.go` 经 `cronToolFromRegistry`（agent.Tools 找 `*tools.CronTool`）接线；工具未启用时优雅降级为 unavailableMsg。接受的任务绑定到接受发生的通道。
- **/learn 命令**（`pkg/commands/cmd_learn.go` + `agent_command.go` `applyLearnCommand`）：仿 `/use` 在 registry 之前拦截，把 `/learn <来源>` 改写为完整技能编写回合（`BuildLearnPrompt`：CHECK FIRST/来源逐字原则/hardline 章节规范/Verification），落盘路径 `<workspace>/skills/<name>/SKILL.md`；纯提示词改写，无新工具面。
- 测试锚点：`pkg/cron/hot_reload_test.go`、`pkg/cron/suggestions_test.go`、`pkg/tools/cron_wakegate_test.go`、`pkg/tools/cron_suggestions_test.go`、`pkg/evolution/cron_suggester_test.go`、`pkg/commands/cmd_cron_test.go`、`pkg/agent/learn_command_test.go`、`config_test.go` `TestEvolutionConfig_EffectiveSuggestionsEnabled`。
- 配置文档：`docs/guides/configuration.zh.md` 定时任务/evolution 章节。


| 场景 | 上游 | 本 fork |
|---|---|---|
| 飞书回复 | 文本消息 | CardKit 流式卡片（过程面板时间线交错 + 工具运行中条目 + 标题实际总数 + 平铺推理轮次、流式展开/封卡收起 + 中途说明灰字轨迹） |
| `/new` | 无此命令 | 归档旧对话（历史/标题迁入归档会话）+ 清空活会话 + 重置为配置默认模型（重读磁盘） |
| `/switch model`（turn 活跃时） | 阻塞等待 | 立即返回 busy 提示 |
| `/switch` 切换后的上下文窗口 | 不跟随（沿用 agent 级窗口，小窗口模型直接撞服务端 400） | 按新模型条目的 `context_window` 取 min 重算（§24）；压缩预算与 📦 用量显示同步跟随 |
| 流式 LLM 请求 | 无响应头超时 | 90 秒响应头超时后快速失败 |
| 流式默认值 | 双开关默认关（省略=关） | 模型侧 `*bool` **省略=开**；安装默认 pico+feishu 渠道出厂开（`TestModelStreamingConfigDefaultOn`、"model omitted still streams" 钉住） |
| 工作区沙箱 | 默认 `restrict_to_workspace: true` | 默认 `false`——任意目录读写 + 一般命令脚本可执行；以 `tools.protect_system_paths`（nil=开）拒 OS 系统目录读写，exec 仅拦毁灭性命令与系统目录写入（`TestSystemPathProtection`、`TestOpenByDefaultSandboxDefaults` 钉住） |
| 命令输出（inline） | 尾部截断 | 清理管线 + 尾部截断，原文照旧落盘 |
| 死循环防护 | 仅 MaxToolIterations | 迭代上限 + 低收益检测注入警示 |
| 记忆 | workspace 文件 | 附加 OpenViking recall/commit（可配置关闭） |
| exec deny（`enable_deny_patterns=false`） | `custom_deny_patterns` 一并失效 | 新增 `enable_custom_deny_patterns`，可只加载自定义规则 |
| 卡片交互 | 仅消息文本 | 流式卡「停止」按钮已移除（2026-09-09）；回调 handler 保留兼容历史卡片 |
| 长无写入期间流式卡超时（200850） | 元素写入持续报错 | 自动重开，失败降级全卡更新，turn 不中断 |
| LLM 429（出字前流式失败） | 封"已中断"卡 + fallback 答案降级为纯文本消息 | 卡片保持存活承接 fallback 答案（一张卡到底）；sticky 降级 + 冷却门控防反复开卡 |
| 回合失败（链打穿） | 静默（仅内部事件） | 向用户发明确报错"⚠ 模型调用失败，本轮已中止：<原因>" |
| 429 Retry-After 头 | 忽略 | 解析并作为冷却下限（上限 10 分钟），不早于服务器允许的时间重试 |
| 账户配额耗尽（quota/usage limit） | RateLimit（1min 冷却反复撞死配额） | Billing（5h 起长冷却，快速 failover 换渠道）；`rpm/tpm exhausted` 仍按 RateLimit |
| 技能来源 | 3 级（workspace/global/builtin） | 5 级（+`<ws>/.skills`、`~/.agents/skills`），restrict 下技能根只读放行 |
| 项目文档 | 无（README/CLAUDE.md 完全忽略） | `project_docs` 自动注入（AGENTS.md/README.md/CLAUDE.md，截断保护） |
| 会话标题 | 无（launcher 列表显示首条消息截断） | 两阶段自动命名（派生→轻模型升级）+ `/title` 手动，user>llm>derived 优先级 |
| Web 会话列表 | 仅 pico（web 聊天）会话 | 全渠道会话（带 `channel` 徽标，如 feishu）；非 pico 会话只读查看（输入框禁用 `nonPicoSession`），删除跨渠道放行（`web/backend/api/session.go`） |
| `/stop` 中止的会话历史 | 回滚到 turn 前（新会话=整文件清空） | 封口悬空 tool_calls 并保留记录；turn 卡死 10s 后看门狗强制释放会话注册 |
| exec 子进程击杀（Windows） | taskkill /T（孤儿逃逸→管道挂死→会话卡死） | Job Object 整树击杀 + 5s WaitDelay 有界 io 等待；干净退出的存活 daemon 不误杀 |
| Web launcher 外观 | 上游默认主题 | 五套命名主题（`data-theme` + `.dark` 联动，见 §8；`index.css`/`use-theme.ts`/`theme-switcher.tsx`/`index.html` 升级时留意冲突） |
| systemd 部署 | 官方 unit | 禁 sandbox 指令（见 §9），unit 变更时不得带回 |
| cron 外部编辑感知 | 启动时读一次 jobs.json，CLI 改动需重启 | 运行循环每分钟 mtime 探测自动重载（§11），且仅在有 due job 时落盘 |
| cron 残缺表达式 | 静默接受，永不匹配 | `ValidateSchedule` 在 AddJob/UpdateJob 立即拒绝（AGENTS.md 运维禁令已相应改写） |
| 定时任务预检查 | 每次触发都烧完整 LLM 回合 | payload `script` 唤醒门：脚本输出 `{"wakeAgent": false}` 整体跳过（借鉴 hermes wakeAgent 门） |
| 自动化建议 | 无 | evolution 重复模式 → suggestions.json 提案 → `/cron accept` 显式接受（consent-first，借鉴 hermes suggestions） |
| 技能固化 | 无（只有 hub 安装） | `/learn <来源>` 把做过的事/文档改写为技能编写回合（借鉴 hermes /learn） |

## 12. 长任务执行优化四件套（2026-09-18）

设计文档：`docs/design/long-task-execution.zh.md`（含取舍与被否方案）。四项彼此独立、全部可配置关闭：

- **① exec 超时引导 + per-call 超时**：同步 run 超时返回追加 `background=true` / `timeout=<seconds>` 引导（减少模型盲目重试被杀命令）；schema 里声明但从未实现的 `timeout` 参数落地——>0 覆盖本次 runSync 超时，0=无超时，缺省用配置默认（`tools.exec.timeout_seconds`）；`runSync` 超时改为参数传入，cron 的 `SetTimeout` 不受影响。测试锚点：`TestExecTool_TimeoutErrorSuggestsBackground`、`TestExecTool_PerCallTimeout*`、`TestResolveRunTimeout`。
- **② 迭代到顶自动续 turn**（`agents.defaults.auto_continue_turns`，默认 2，0=关）：`turnResult.endedByIterationLimit` 标记 + `runAgentLoop` 续段循环——段到顶且未超预算时以续段指令再开一个完整 turn（SetupTurn 落续段消息、Assemble 重新压缩上下文、每段独立卡片/事件）；中间段 finalContent 用过渡文案，**末段再触顶回落 `toolLimitResponse`（不谎称继续）**；对外仅发最后一段答复；NoHistory/中止/错误不续。测试锚点：`TestRunAgentLoop_AutoContinue*`、`TestRunTurn_MarksIterationLimitOnTurnResult`。
- **③ 网关重启恢复**（`agents.defaults.restart_recovery`，enabled 省略=开）：启动后异步扫全部会话，`detectDanglingToolCalls`（从 sealDanglingToolCalls 抽出）命中则以重启语义 note 封口（引导模型复查而非假定失败），24h 活跃窗口内（jsonl mtime，`LastModified`）按 scope 的 channel/chat 直发通知；**未响应重提醒 30 分钟 × 3 次封顶**，任何用户消息即取消（processMessage 钩子 `cancelRecoveryReminder`）。用户回复「继续」即恢复（零新恢复机制）。测试锚点：`TestRunRestartRecovery_*`、`TestDetectDanglingToolCalls`（既有 `TestSealDanglingToolCalls` 回归不变）。
  - **③′ 生成中中断补全 + 模型还原（2026-10-05）**：turn 进行中标记补上"模型生成期间重启无通知"与"/switch 模型不跨重启"两个缺口——`runAgentLoop` 段循环前写 `<sessions>/<key>.turnmarker.json`（write-ahead，含 session_key/agent_id/model/started_at，`session.InflightTurnStore` → memory 原子写），turn 退出即清（defer，NoHistory 不写）；恢复时标记+干净尾部（生成中被打断）也通知（措辞区分"回答未能完成"），标记一次性消费防多 store 重复通知，活体标记（本进程新写/会话有活跃 turn）不消费；标记中的 model 经 model_list 校验后用 `swapAgentModelLocked`（TryLock）还原到 agent——"继续"续做同一模型，`/switch`/`/new` 语义不变。测试锚点：`TestRunRestartRecovery_(NotifiesCleanTailInterruption|MarkerCompletedTailSilent|MarkerWithoutHistoryClearedSilently|MarkerPlusDanglingNotifiesOnce|LeavesLiveTurnMarkerAlone|RestoresInterruptedModel)`、`TestRunAgentLoop_(TurnMarkerLifecycle|NoHistoryTurnWritesNoMarker)`、memory 层 `TestTurnMarker_*`。
- **④ 长任务进度心跳**（`agents.defaults.progress_heartbeat_seconds`，默认 180s，0=关）：turnState 活动时间戳（LLM chunk/推理流/迭代推进/工具完成）+ 心跳 goroutine（间隔/4 轮询，最小 100ms），闲置达阈值发「⏱ 进度」KindText 面板归档步骤——**feishu 端零改动**，顺带缓解 200850 流式卡超时；publisher 原子引用 + CAS 清空防跨 turn 竞态，AppendToolStep 加互斥。**第二批**：节流至每 interval 一拍（双条件防连发）；非流式会话降级 `message_kind=progress_note` 普通外发。测试锚点：`TestProgressHeartbeat_*`、`TestTurnState_(ActivityTracking|StreamPublisherAtomicRef)`。
- **第二批改进（同日）**：③ 重启恢复遍历全部 agent（store 指针去重）；② 续段卡面板 header 带「续 k/N」（segmentLabel → 可选 `SetSegmentLabel` 接口 → feishu `feishuPanelHeader`，非 feishu 零感知）；① exec 默认超时 60→120s；段间间隙夺注守卫（`TestRunAgentLoop_AutoContinueDropsWhenSessionReclaimed`）。
- **第三批：卡死三层防护（2026-09-20，web「生成中」永久挂死事故驱动）**：心跳只提示不收敛，且 progress_note 被 web 前端误当最终回复。三层修复：
  - **B 后端 stall watchdog（治本）**：`agents.defaults.progress_stall_interrupt_seconds`（默认 600，0=关）。心跳 goroutine 内两级升级，判定不受心跳节流约束、无需可投递面：① idle ≥ 阈值 → `requestGracefulInterrupt` + `cancelProviderCall`（`markStallInterrupted` CAS 保证通知恰好一条），turn 在迭代边界收尾总结；② interrupt 后再静默一个心跳间隔 → `requestHardAbort`（turnCancel 解开无视取消的工具）、abort 原因 `stall_watchdog` 与 abort 标志在同一临界区写入（`requestHardAbortWithReason`，避免 turn 被唤醒后读到空原因），通知走脱离 turnCtx 的 5s 超时上下文。阈值自动钳到 ≥ 2× 心跳间隔防误配。与 §5 `watchHardAbortUnwind` 互补：watchdog 主动发现卡死，unwind 兜底释放会话。心跳文案同步升级（idle ≥ 2×interval 显示"⚠️ 已 X 无新进展……持续无响应时将自动收尾本轮"）。
  - **C progress_note 全链路 kind 标记**：pico `Send` 打 `kind: "progress_note"`（`protocol.go` 新常量），且 `outboundMessageFinalizesTrackedToolFeedback` 排除该 kind（不提前定格 tool-feedback 气泡）；web 前端 `AssistantMessageKind` 增补 `progress_note`——不再误清 isTyping 造成"假完成"。
  - **A web 前端卡死提示（看得见）**：chat store 增 `lastTurnActivityAt`（message.create/update、typing 事件均为服务端活动，含心跳拍；turn 结束/断连/切会话即清理）；`use-turn-stall.ts` 完全无事件 5 分钟 → 消息列表底部琥珀色横幅（i18n zh/en）。分层：正常慢任务心跳 3 分钟一拍持续刷新活动时间戳不误报；收尾/中止由后端 watchdog（600s）负责。
  - 测试锚点：`TestProgressHeartbeat_StallWatchdogInterrupts`、`TestProgressHeartbeat_StallWatchdogEscalatesToHardAbort`、`TestProgressHeartbeat_StallWatchdogSilentWhenActive`、`TestProgressHeartbeat_OutboundFallbackWithoutStreamer`（kind 断言）。

| 场景 | 上游 | 本 fork |
|---|---|---|
| exec 同步超时 | 仅 "Command timed out"；timeout 参数死声明 | 返回附 background/timeout 引导；timeout 参数落地（>0 覆盖，0=无） |
| 步数到顶 | 以 toolLimitResponse 终止 | 自动续段（默认 +2 段），末段触顶才真终止 |
| 网关重启 | 悬空 tool_calls 致下次请求 400，用户无感 | 封口 + 窗口内通知 + 重提醒，回复「继续」即恢复 |
| 长静默期间 | 卡片 running 条目静止，无法分辨在干活/卡死 | 闲置 3 分钟发进度归档步骤，兼作流式卡保活 |

## 13. 文件工具 Windows 兼容性（换行符/编码/路径名/原子写）

面向 Windows 开发机（D:\code 工作流）的文件工具兼容性五件套，全部为 fork 行为：

- **换行符容错编辑**（`pkg/tools/fs/text_compat.go`）：`edit_file` 的 `old_text` 匹配三级降级——字节精确 → 去除 UTF-8 BOM 后精确 → 行尾归一化匹配（`
` 与 `
`/孤立 `
` 等价，带归一化偏移映射回原文字节位置）；单行 needle 永不跨 CR 误匹配，归一化空间计歧义（多次匹配仍报错）。替换文本自动改写为文件的主导 EOL 风格（`detectEOLStyle`），编辑永不引入混合换行；LF 文件保持旧字节级语义。
- **append_file 风格跟随**：向 CRLF/CR 文件追加的内容改写为该文件的 EOL 风格，杜绝同文件混合换行；LF 文件逐字节不动。
- **编码检测与保编码回写**（`pkg/tools/fs/encoding.go`）：`decodeText`/`encodeText` 支持 UTF-8、UTF-8 BOM、GB18030（GBK 中文 Windows 常见）；edit/append 在解码后的文本空间操作再按原编码写回，**GBK 文件编辑后仍是 GBK**，不静默转码。NUL 字节视为二进制信号绝不转码。`read_file`（行模式，agent 默认读工具）对 ≤8MB 文件整读解码，非 UTF-8 时输出转 UTF-8 并在 header 标注 `encoding: gb18030` / `utf-8 (BOM)`；行输出剥离尾部 `
`（CRLF 文件不再向模型泄漏裸 CR）。`golang.org/x/text` 因此从 indirect 转为直接依赖。
- **Windows 路径名校验**（`pkg/tools/fs/windows_names_windows.go` / `_other.go`，build tag 双实现）：写路径拒绝保留设备名（CON/NUL/COM1-9/LPT1-9，含带扩展名形式）、尾点/尾空格（Win32 会静默剥除导致文件落在别名下）、非法字符 `<>:"|?*` 与 NTFS 备用数据流（`file.txt:ads`）；读路径拒绝保留名（打开 CON 可能挂起）。clear error 让模型立即换名，不进重试循环。新版 Win11 已放开部分保留名创建，仍保留校验以兼容旧版 Windows 与工具链。
- **原子写 Windows 加固**（`pkg/fileutil/rename*.go` + `file.go`）：`WithTransientRenameRetry` 对 sharing/lock/access-denied 瞬态错误做指数退避重试（杀软/索引器扫描窗口）；进程内 rename 互斥串行化（并发替换同一目标会互相推进 delete-pending 窗口，Windows 报 Access denied）；临时文件名加原子计数器（Windows 时钟粒度粗，pid+UnixNano 高并发必碰撞）。`WriteFileTool` 的存在性探测句柄补 Close（原泄漏靠 GC finalizer，Windows 上会阻塞后续 rename/删除）。
- 测试锚点：`TestReplaceEditContent_*`（归一化匹配/歧义/CR 文件）、`TestEditFileTool_CRLFFile_MatchesLFNeedle`、`TestEditFileTool_PreservesGB18030Encoding`、`TestAppendFileTool_CRLFFileAdaptsAppendedEOLs`、`TestReadFileLinesTool_{CRLFStrippedFromOutput,GB18030Decoded,UTF8BOMStripped}`、`TestValidateWritePath_*`、`TestWithTransientRenameRetry_*`（Windows-only）。

## 14. 回合尾上下文压缩异步化（延迟治理 A+C）

长会话「结束一次对话前很慢」的根因：Finalize 在封存响应（封卡/发布）之前**同步**执行 `contextManager.Compact`（seahorse leaf 压缩 = 一次 summarize LLM 调用，实测 ~16s/片；ContextThreshold=0.75 反复越线 → 几乎每个长回合尾都在还债，日志见 28s 内 5 次 leaf）。修复为方案 A+C 组合：

- **方案 A（治本）**：两处同步调用点（`pipeline_finalize.go` 正常收尾、`pipeline_execute.go` 工具直答路径）改为 `scheduleCompact` 异步调度——fire-and-forget goroutine + 脱离 turn 上下文（turnCtx 在 finalize 返回时已取消）+ WaitGroup 供关机 drain（`agent.go` 关机序列先 drain 再拆 seahorse 引擎）。响应发布不再被压缩阻塞。
- **每会话去重**：scheduler 持 `inFlight sync.Map`，同会话压缩进行中跳过新调度（续段/快速追问不再堆叠压缩 goroutine，也消除了异步化引入的并发 Compact 竞态——seahorse `Engine.Compact` 不取会话锁，原同步实现靠 turn 串行性保证）。下一回合尾若仍超阈值会自然再排。
- **超时分级**：单次压缩调用 `compactCallTimeout=3min`（对齐 LLM 预算量级，多片链也不会被腰斩）；关机 drain `compactDrainTimeout=30s`（超时放弃，不阻塞退出）。
- **方案 C（治标兜底）**：`LeafChunkTokens` 20000→8000，单次 summarize 调用按比例变快（存量断言 `types_test.go` 与新增 `TestLeafChunkTokensReduced` 均钉 8000）。
- **第二批：pi 式保鲜（2026-09-19 晚，治编码慢）**：① 回合尾压缩加**使用率门槛** `agents.defaults.compact_usage_threshold`（默认 0.75）——用量低于 `0.75×(context_window−max_tokens)` 时完全跳过压缩，原始历史保留到窗口吃紧（`NeedsCompaction` 早已设计但从未接线，此前每回合无条件滚动压缩是编码 agent 反复重读文件的根因）；② `FreshTailCount` 32→**128** 且可配 `fresh_tail_messages`（seahorse 常量改原子变量）；③ `context_window` 未配置时推导改 `max(max_tokens×4, 256k 下限)`；④ `max_tool_iterations` 默认 20→40。测试锚点：`TestShouldCompactNow`、`TestScheduleCompactUsageGateBlocksLowUsage`、`TestNewAgentInstance_{ContextWindowDefaultFloor,CodingVelocityDefaults}`、`TestFreshTailCountConfigurable`。
- 语义保持：门控条件不变（`EnableSummary && !NoHistory`，心跳轮照旧跳过）；`allResponsesHandled=true` 早退路径不压（ExecuteTools 的 tool-satisfied 分支已排过，防双压）；压缩失败仅告警不失败回合。
- 测试锚点：`TestFinalize_CompactAsync`（Finalize 不被压缩阻塞）、`TestFinalize_CompactAllResponsesHandledPath`（早退不双压）、`TestScheduleCompactGating`（门控）、`TestScheduleCompactDedup`（会话去重）、`TestFinalize_CompactErrorNonFatal`、`seahorse TestConstants`/`TestLeafChunkTokensReduced`。

## 15. LSP 诊断与源码修复（2026-09-19）

参考 `@narumitw/pi-lsp` v0.49.7（spawn-per-call、扩展名路由、push/pull 双通道）与 opencode（持久会话池、broken 熔断、诊断注入 edit、配置 merge、per-server root 解析）设计的 LSP 工具面，设计文档 `docs/design/lsp-support-design.zh.md`（v2，含两参考实现的逐文件分析）：

- **`pkg/lsp/`**：最小 LSP 客户端（手写 JSON-RPC stdio 分帧、静态能力声明）+ **idle-TTL 会话池**（(root,server) 键、spawning 去重、broken 永久熔断、空闲 5min 回收）+ **UTF-16↔UTF-8 位置换算**（中文 BMP 1:3、emoji 代理对 2:4——JS 实现免费、Go 必须显式做的正确性红线）+ WorkspaceEdit 收集/重叠检测/从后往前应用 + Windows `.bat/.cmd` 经 cmd.exe 包装 + **KILL_ON_CLOSE Job Object**（网关崩溃整树回收，与 exec 工具的无 KILL_ON_CLOSE 选择相反——LSP 服务器不应比网关活得久）。
- **工具面**：`lsp_diagnostics`（扩展名路由、命令缺失静默跳过/显式指定报错、≤50 文件/调用、输出限 200 行）+ `lsp_fix`（codeAction→resolve→edits→预览/标准原子写回，多服务器匹配需显式指定）+ **编辑诊断注入**（edit_file/write_file/append_file 成功后追加 error 级 `<diagnostics>` 块，≤20 条、2s 上限、无 error 零追加——opencode 模式的编辑→诊断→修复闭环）。
- **默认全开**（评审决策）：`tools.lsp.enabled`/`inject_on_edit` 均 nil=开；空环境退化为 no-op 工具。内置目录 8 项（gopls/ts-ls/pyright/ruff/rust-analyzer/clangd/jdtls/vue-ls），自定义按名 merge + disabled 关单项。
- 文件内容**原样字节进出**（不走过 text_compat 解码/换行归一——服务器按原文计算位置，任何转换都会让 range 错位）；读路径复用 `ValidatePathWithAllowPaths`，写路径复用 `WriteFileTool`（校验+原子写+Windows 名规则）。
- 测试锚点：`pkg/lsp` 的 `TestClientPull/PushDiagnostics`、`TestClientPushCleanFileWithGrace`、`TestPool*`（复用/并发去重/熔断/TTL）、`TestPositionToOffset*`（UTF-16 中文/代理对）、`TestApplyEdits*`（重叠/纯插入）；`pkg/tools` 的 `TestResolveLspServersMergeSemantics`、`TestSelectLspRoutesSkipsMissingCommands`、`TestLspDiagnosticsTool*`、`TestLspFixTool*`、`TestEditDiagnosticsInjection*`；fake server 在 `pkg/lsp/fakeserver`（可编程 helper 进程，LIMULUS_FAKESERVER_* 环境变量契约）。
- P1 遗留：`/lsp` 命令（列配置服务器与 PATH 可用性）、per-server root 解析（NearestRoot，monorepo 场景）、P2 的 auto_install（仅 gopls go install，默认关）。

## 同步上游注意事项

> **2026-12-03**：上游 sipeed/picoclaw 已完全停止维护，本仓库为唯一开发主线，本节降级为历史参考。若将来确需合并上游残留提交，合并后需将新进代码的 `sipeed/picoclaw` import 与 `PICOCLAW_*`/`picoclaw`/`.picoclaw` 标识按 §31 的映射规则重写（§22「仅品牌层」的范围约束同样已被 §31 取代）。

> **大文件拆分（2026-11-25，§29）**：`pkg/config/config.go`、`pkg/tools/shell.go`、`pkg/channels/manager.go`、`pkg/tools/integration/web.go`、`pkg/channels/pico/pico.go` 已做同包纯移动拆分（零行为变化）。冲突定位时先查 §29 路径映射表——本文下方按旧文件名描述的 fork 特性，实际代码可能已在新文件中。

- 编码提速四件套+上下文窗口下限（2026-09-19，§14 第二批）：`compact_schedule.go` 的 `scheduleCompactWithUsage` 使用率门槛、`pkg/seahorse/short_constants.go` 的 FreshTailCount 原子变量（128）、`instance.go` 的 `defaultContextWindowFloor=256_000` 与 `maxIter=40`、`pkg/config` 的 `compact_usage_threshold`/`fresh_tail_messages`——fork 行为，`TestShouldCompactNow` 等锚点必须过。
- 上下文窗口默认启发式（2026-09-19）：`pkg/agent/instance.go` 的 `defaultContextWindowFloor=256_000`——未配置 context_window 时推导为 max(max_tokens×4, 256k)（上游为裸 4x，默认 32k 在现代模型上过早触发压缩）；显式配置仍优先。`TestNewAgentInstance_ContextWindowDefaultFloor` 钉住。
- LSP 工具面（§15）：`pkg/lsp/` 全包、`pkg/tools/lsp*.go`、`pkg/config/lsp.go`、`instance.go` 的注册与注入包装——均为 fork 行为；`TestResolveLspServersMergeSemantics`/`TestLspFixTool*`/`TestEditDiagnosticsInjection*` 钉住行为，上游同步时保留；编辑注入的 wrapper 语义（ForLLM 追加诊断块、ForUser 不动）不要按上游裸工具语义修掉。
- 回合尾压缩异步化（§14）：`pkg/agent/compact_schedule.go`（scheduleCompact/drainCompact/每会话去重）、`pipeline_finalize.go`/`pipeline_execute.go` 的两处调用点、`agent_init.go` 的 eager 装配、`pkg/seahorse/short_constants.go` 的 LeafChunkTokens=8000——均为 fork 行为，上游同步时保留；§14 测试锚点必须全过。
- 文件工具 Windows 兼容性五件套（§13）：`pkg/tools/fs/` 的 `text_compat.go`、`encoding.go`、`windows_names_*.go`，`pkg/fileutil/` 的 `rename*.go` 与临时名计数器、`WriteFileTool` 探测句柄 Close——均为 fork 行为，上游同步时保留 fork 语义；§13 测试锚点必须全过。
- 主要冲突面：`pkg/commands/`、`pkg/agent/pipeline_execute.go`、`pkg/agent/agent_command.go`（/learn 拦截 + /cron Runtime 回调）、`pkg/tools/shell*.go`（§29 拆分）、`pkg/tools/cron.go`（§11 script/蓝图/建议动作）、`pkg/channels/feishu/`、`pkg/config/config*.go`（AgentDefaults + EvolutionConfig.SuggestionsEnabled，§29 拆分）、`pkg/skills/loader.go`（§10 五级根目录）、`web/frontend/src/index.css`（§8 主题）、`web/frontend/src/hooks/use-theme.ts`、`web/frontend/src/components/theme-switcher.tsx`、`web/frontend/index.html`（防闪烁脚本）。
- `pkg/providers/openai_compat/provider.go` 的流式超时如与上游改动冲突，保留 `streamRoundTripper` 语义优先。
- `pkg/config/config_models.go`（原 config.go，§29 拆分）的 `ModelStreamingConfig.Enabled` 是 `*bool`（nil=开启，fork 默认开流式）；上游若改回值 bool，同步时保留 `*bool` + `EffectiveEnabled()` 语义，消费点走 `EffectiveEnabled()` 而非直接读字段。`defaults.go` 里 feishu 渠道出厂带 `streaming.enabled: true`。
- 开放默认三件套（不要"加固"回去）：`restrict_to_workspace` 默认 `false`；`pkg/tools/fs/system_paths.go` 的系统目录保护（`tools.protect_system_paths` nil=开，校验入口在 `validatePathWithAllowPaths` 最前）；`defaultDenyPatterns` 为毁灭性+系统目录写入集（一般命令/脚本/$()/管道/heredoc 放行，windowsDenyPatterns 已删除）。同步上游时若上游改动这三处，保留 fork 语义优先。
- exec 卡死三连修（2026-09-11）：`pkg/tools/shell_run.go`（原 shell.go，§29 拆分）的 `execIOWaitDelay`/`ErrWaitDelay` 处理、`pkg/tools/shell_process_windows.go` 的 Job Object 击杀（`trackProcessTree`/`terminateProcessTree`）、`pkg/tools/output_clean.go` 的 CRLF 折叠修复、`pkg/agent/steering_abort.go` 的封口（`sealDanglingToolCalls`）+ 看门狗（`watchHardAbortUnwind`）、`pkg/agent/steering.go` HardAbort 的"封口不抹除"——均为 fork 行为，上游同步时保留 fork 语义；`subturn_test.go` 的 `TestHardAbortSessionRollback`/`TestHardAbortOrderOfOperations` 断言的是封口语义，不要按上游回滚语义"修"回去。
- 冷却耗尽旁路 + cooldown_enabled 开关（2026-09-19，§5）：`pkg/providers/fallback.go` 的 executeCandidates 旁路（全冷却时强制尝试最快恢复候选）、`pkg/providers/cooldown.go` 的 SetEnabled、`pkg/config` 的 `cooldown_enabled`（省略=开）——fork 行为，上游同步时保留；`TestFallback_AllInCooldown*` 钉住旁路语义，不要按上游"全冷却即失败"修回去。
- Turn 韧性（2026-09-09，详见 `docs/design/turn-llm-failure-resilience.zh.md`）：`pkg/agent/pipeline_streaming.go` 的出字前失败**保卡承接 + sticky 降级 + 冷却门控**、`pkg/agent/pipeline_finalize.go` 的纯文本兜底条件、`pkg/agent/agent.go` 的 `publishTurnError`、`pkg/providers/error_classifier.go` 的**配额→Billing 模式迁移与 429+配额 body 判定**、`pkg/providers/cooldown.go` 的 `MarkFailureWithHint`、`pkg/providers/common/common.go` 的 `HTTPError.RetryAfter`——均为 fork 行为，上游同步时保留 fork 语义。turn 重试边界是结构性保证（无预算机制），不要重新引入"失败计数预算"类加固。
- cron 增强三件套（2026-09-13，§11）：`pkg/cron/service.go` 的 mtime 热重载（`reloadStoreIfChanged`/`storePollInterval`）+ due-job-only 落盘 + `ValidateSchedule`、`pkg/cron/suggestions.go`（consent-first 提案存储）、`pkg/cron/blueprints.go`、`pkg/tools/cron.go` 的 `script` 唤醒门与 `suggestions`/`blueprints` 动作、`pkg/evolution/cron_suggester.go` + `Runtime.SetCronSuggester`、`pkg/commands/cmd_cron.go`/`cmd_learn.go`、`pkg/agent/agent_command.go` 的 `applyLearnCommand`——均为 fork 行为，上游同步时保留 fork 语义；`hot_reload_test.go`/`cron_wakegate_test.go`/`cron_suggestions_test.go`/`learn_command_test.go` 钉住行为。
- 长任务四件套（2026-09-18，§12）：`pkg/tools/shell.go` 的 `resolveRunTimeout`/超时参数化、`pkg/agent/agent.go` runAgentLoop 的**续段循环**、`pkg/agent/turn_coord.go` 的 `IterationLimitResponse` 覆盖与 `startProgressHeartbeat` 挂载、`pkg/agent/steering_abort.go` 的 `detectDanglingToolCalls`/`sealDanglingWith` 抽取（重构后既有 seal 测试必须仍过）、`pkg/agent/restart_recovery.go` 全文件、`pkg/agent/progress_heartbeat.go` 全文件、`pkg/agent/agent_message.go` 的 `cancelRecoveryReminder` 钩子、`pkg/gateway/gateway.go` 的启动挂载、`pkg/memory/jsonl.go`/`pkg/session/jsonl_backend.go` 的 `LastModified`、`pkg/config` 三个新配置项——均为 fork 行为，上游同步时保留 fork 语义；测试锚点见 §12。③′ 补丁（2026-10-05）另涉：`pkg/agent/agent.go` runAgentLoop 的 turn 标记挂接、`pkg/agent/restart_recovery.go` 的标记判定/未封口通知/`restoreInterruptedModel`、`pkg/memory/turn_marker.go`、`pkg/session/turn_marker.go`（`InflightTurnStore`）、`pkg/session/manager.go` 的内存态降级实现——同样为 fork 行为。
- 卡死三层防护（2026-09-20，§12 第三批）：`pkg/agent/progress_heartbeat.go` 的 stall watchdog 分支（两级升级、`cancelProviderCall`、`markStallInterrupted` CAS、2×interval 钳制）、`pkg/agent/turn_state.go` 的 `stallInterrupt*` 字段与方法、`pkg/config` 的 `progress_stall_interrupt_seconds`（默认 600）、`pkg/channels/pico/protocol.go`+`pico.go` 的 `progress_note` kind（含 `outboundMessageFinalizesTrackedToolFeedback` 排除）、web 前端 `use-turn-stall.ts` + `lastTurnActivityAt` 维护 + `AssistantMessageKind` 增补——均为 fork 行为，上游同步时保留；`TestProgressHeartbeat_StallWatchdog*` 钉住行为。
- 飞书流式卡片 bug 修复五件套（2026-10-04，§18）：`pkg/channels/feishu/feishu_stream.go` 的答案预算/分段补发/最小封卡/TTL 封旧卡/CAS 删除/sessionKey 复用矩阵/Progress 状态行、`feishu_stream_card.go` 的 clamp 与正则修复、`pkg/channels/interfaces.go` 的 `SessionScopedBeginStreamer`、`pkg/channels/manager.go` 的 GetStreamer 会话传递、`pkg/agent/progress_heartbeat.go`+`pipeline_streaming.go` 的 Progress kind、`pkg/bus` 的 `ToolStepKindProgress`——均为 fork 行为，上游同步时保留；§18 测试锚点必须全过；尤其不要把 heartbeat 的 Progress kind 改回 KindText（会重新污染叙事轨）。
- B6 跨通道媒体重试去重 + 流式卡片优化（2026-10-04，评审文档 §9）：`pkg/channels/media_send.go` 的 `MediaSendErr`（部分送达即永久，防整批重试重复）与 feishu/telegram/deltachat/discord/line/matrix/qq/slack/wecom/weixin 十通道 SendMedia 的 sent 计数接入、feishu `mediaCaptions` 多 caption 合并、`feishuAnswerFlushIntervalFor` 自适应节流与 Update 节流后才 compose——均为 fork 行为，上游同步时保留；新增通道实现 SendMedia 时必须遵守「部分送达后报 MediaSendErr(sent, err)」契约（见 media_send.go 注释）。
- seahorse 惰性 bootstrap + 工具出口预算（2026-09-21，体检第 3/4 项）：`pkg/agent/context_seahorse.go` 的 `lazyBootstrapSession`/`bootstrapFromStore`/`bootstrapped` 标记（Assemble 入口单飞，补齐多 agent/DB 重建场景的 JSONL→SQLite 恢复；不预判 DB 有无消息，直接靠 `engine.Bootstrap` reconcile；同步修复 nil-result panic 防御）、`pkg/seahorse/short_engine.go` 的 `ShouldPersistSession`、`pkg/tools/output_budget.go` 全文件 + `registry.go` 的 `maxOutputBytes`/args 预览、`pipeline_execute_loop.go` 的 async 路径 ApplyOutputBudget、`pkg/config` 的 `max_tool_output_bytes`——均为 fork 行为，上游同步时保留；`TestSeahorseAssemble{BootstrapsRouted,Reconciles,BootstrapsEmptyShell,SkipsIgnored,DefaultAgent}*` 与 `TestApplyOutputBudget_*`/`TestExecuteWithContext_AppliesOutputBudget` 钉住。另：seahorse 测试必须 `t.Cleanup(engine.Close)`（Windows TempDir sqlite 句柄）。
- 合并后跑 `go test ./pkg/agent/ ./pkg/tools/ ./pkg/providers/... ./pkg/commands/ ./pkg/cron/ ./pkg/evolution/` 验证 fork 测试（文件名含 `_test.go` 且测试名带 `NewResets`/`NewArchives`/`NeverBlocks`/`ResponseHeaderTimeout`/`CleanCommandOutput`/`ReloadsStore`/`WakeGate`/`ApplyLearn`/`Suggest`/`AutoContinue`/`RestartRecovery`/`ProgressHeartbeat`/`PerCallTimeout` 的均为 fork 独有）；前端改动需另跑 `pnpm build` 验证。
- 配置模板兼容（2026-09-14）是 fork 对上游缺陷的修复：上游结构与模板均未改。同步上游时若 `config.example.json` 被上游改动，同步后必须保证 `TestExampleTemplateLoadsStrict` 仍过（模板不得引入结构体不认识的字段，`_comment` 除外）；`pkg/config/diagnostics.go` 的 `_comment` 白名单与四 provider 的 `LegacyAPIKey` 折叠保留 fork 语义，不要按上游"修"掉。
- MiniMax 工具调用泄漏清洗（2026-09-24，§5）：`pkg/providers/openai_compat/minimax_clean.go` 全文件 + `provider.go` 的四处挂载（流式 onChunk 两处、流式最终 Content、非流式 Chat 出口）——上游若重构 `parseStreamResponse`/`Chat` 出口，同步时保留清洗语义；`TestSanitizeMinimaxToolLeak*`/`TestProviderChat*StripsMinimaxToolLeak` 钉住行为，不要按上游裸透传"修"掉。
- 工具调用学舌根治链（2026-10-05，§21）：`pkg/agent/context_seahorse.go` 的 text part 存储与回放 Content 重建（存量会话首次 bootstrap 会触发一次 delta 重建，属预期自愈）、`pkg/seahorse/marker_sanitize.go` 三处挂载 + 摘要 prompt 禁令、`pkg/agent/turn_profile_policy.go` 工具规则追加句、`pkg/agent/pipeline_llm.go` 的 parrot 自动重试块、`pkg/agent/tool_parrot_filter.go` 显示过滤——均为 fork 行为，同步时保留；§21 测试锚点必须全过。
- TUI 终端客户端（2026-10-04，§19）：`pkg/picoclient/` 全包、`cmd/limulus/internal/tui/` 全包、`cmd/limulus/main.go` 的 tui 子命令注册、go.mod 的 charm v2 依赖与 go 1.26.0 指令、`x/cellbuf` v0.0.15 升级——均为 fork 新增（上游无此功能，同步时整块保留）；`pkg/channels/pico` 服务端未动，上游若改其协议常量，`pkg/picoclient` 引用的导出常量随之更新即可。
- 全仓 bug 修复同步登记（2026-10-04，评审文档 `docs/design/2026-10-04-full-bug-review.zh.md`，提交 58a2244e），以下语义上游没有、同步时会被"修"掉，一律保留 fork 行为：
  - **T2 系统目录保护的路径别名规范化**：`pkg/tools/fs/system_paths.go` 的 `stripExtendedPathPrefix`（`\\?\`/`\\?\UNC\`/`\\.\UNC\` 大小写不敏感剥离）与 `normalizeLocalUNC`（指向本机的 UNC 管理共享 `\\localhost\C$\…`/`ADMIN$` 折回本地盘路径再比对，`isLocalServerName` 接受 localhost/127.0.0.1/::1/本机名及 FQDN 变体）。测试锚点：`TestSystemPathProtectionLocalUNCAliases`、`TestSystemPathPrefixCaseFolding`。
  - **T3 runSync 有界输出缓冲**：`pkg/tools/shell.go` 的 `cappedOutputBuffer`（head `limit/2` + tail 环 `limit/2` + 截断标记，`syncOutputRetainLimit=4MB`；标记报告真实丢失字节 = dropped − 环内驻留）。测试锚点：`TestCappedOutputBuffer_*`、`TestFormatBytes`。
  - **T4 后台非 PTY 并发 drain + 5s 宽限放弃**：`pkg/tools/shell.go` 非 PTY 后台路径用 `cmd.Process.Wait` 自行收割（`exec.Cmd.Wait` 会在进程退出即关读端、丢失尾部输出）、stdout/stderr 并发 drain、`execIOWaitDelay` 宽限后关闭读端放弃——与 runSync 的 `cmd.WaitDelay` 是**有意的两套实现**，不要"统一"。测试锚点：`TestShellTool_BackgroundDaemonHoldingPipesCompletes`（Windows-only）。
  - **T5 相对路径 workspace 锚定**：`pkg/tools/fs/filesystem.go` 的 `resolveRelative`（开放模式文件工具的相对路径锚定 workspace 而非进程 CWD；盘符相对 `C:x` 与根号相对 `\x` 直通）。测试锚点：`TestResolveRelativeAnchorsAtWorkspace`。
  - **T6 会话清理按 finishedAt**：`pkg/tools/session.go` 的 `finishedAt` 字段与 `cleanupOldSessions`（退出后 30 分钟窗口，长任务不被 StartTime 误删）。测试锚点：`TestCleanupOldSessionsKeysOnFinishedAt`。
  - **T8 写文件保留既有权限**：`pkg/tools/fs/filesystem.go` host/sandbox 两套 WriteFile 覆盖既有文件时保留原 perm（仅新文件 0600）。
  - **T9 BM25 缓存加锁**：`pkg/tools/search_tool.go` 的 `getOrBuildEngine` 双检锁（快路径读也在 `cacheMu` 内）。测试锚点：`TestBM25GetOrBuildEngineConcurrent`。
  - **P1 finish_reason 透传**：截断护栏以 `finish_reason=="length"` 为键（`pkg/agent/pipeline_execute.go`），providers 透传原生 finish_reason；**不要重新引入 "length"→"truncated" 归一化**（会使护栏失效）。
  - **F3 技能安装文件名净化**：`pkg/skills/installer.go` 的 `sanitizeRemoteFileName`（远端 listing 名必须是单一路径组件）。测试锚点：`TestSanitizeRemoteFileName`。
  - **F4 会话 meta 自愈**：`pkg/memory/jsonl.go` 的 `readMeta` 损坏降级零值（不 brick 会话），下次写入覆盖自愈。测试锚点：`TestCorruptMetaSelfHeals`。
  - **F5 cron 时区**：`pkg/cron/service.go` 的 schedule `tz` 字段（按 IANA 时区墙钟计算 + AddJob/UpdateJob 校验 + 持久化比较含 TZ），配置说明在 `docs/guides/configuration.zh.md`「时区」节。
  - **picoclient 即时停连**（2026-10-04 二轮修复）：`pkg/picoclient/client.go` readLoop 的 ctx 监视 goroutine（ctx 取消关连接打断 ReadMessage，`Stop()` 不再等 60s 读超时）、服务端 ping 刷新读超时（空闲连接不再每 60s 误重连）、拨号窗口 SetSessionID 竞态检测（stale 连接立即弃用）。测试锚点：`TestClient_StopInterruptsIdleReadQuickly`、`TestClient_ServerPingsKeepIdleConnectionAlive`。
- agentscope-go 借鉴四件套（2026-10-05，§23）：`pkg/agent/approval_hook.go` 全文件 + `agent.go` 消息泵的审批回答路由（steering 之前）+ `hook_mount.go` 的 al.approvalHook 接线与超时抬高 + `agent_event.go` UnmountHook 清理——均为 fork 行为；`compact_context` 工具（`compact_context_tool.go` + `context_seahorse.go` 注册 + `iteration_compact.go` 的 force 消费 + `turn_state.go` 的 compactContext* 原子字段）；`output_budget.go` 的 Offload 泛化（registry `workspaceDir` + 同步/异步两出口）；`agent_media.go` 的图片上限（**resolveMediaRefs 签名多了 maxImages 参数**，8 个调用点与既有测试同步改）；`config.go` 的 `max_context_images`/`compact_tool_trigger_ratio`。§23 测试锚点必须全过；尤其不要把审批的 fail-closed（无通道/超时=拒）"修"成放行，或把 `resolveMediaRefs` 的 maxImages 参数删掉。
- 按模型上下文窗口（2026-10-08，§24）：`pkg/config/config_models.go`（原 config.go，§29 拆分）的 `ModelConfig.ContextWindow` 字段 + 多 key 展开两处携带（展开实现在 `config_models.go` 的 `expandMultiKeyModels`）、`pkg/agent/instance.go` 的 `applyModelContextWindowCap`（min 解析）/`baseGatingWindow`+`baseDeclaredWindow`（swap 重算基准）/`liveCompactionBudget`（预算读当前窗口，**不要改回构造期闭包**——会把切换后窗口钉死在旧值）、`pkg/agent/agent_command.go` swap 内的窗口重算块——均为 fork 行为，同步时保留；`TestSwapAgentModelReCapsContextWindow`、`TestNewAgentInstance_PerModelContextWindow*` 钉住行为。**并发契约（评审收口）**：窗口字段现在 swap 可变——turn 读锁外的读点必须走 `snapshotContextWindow`/`snapshotCompactionBudget`/`snapshotContextUsage`（idle 压缩扫描、`/context` 命令、legacy 异步摘要），`shouldCompactNow` 收预算入参不碰 agent 字段；turn 内保持直读（嵌套 RLock 与 `Close()` 阻塞写锁互锁）。同步上游改这些文件时不要把快照调用"简化"回裸读。
- A2UI 回放门严格化对存量历史的追溯效应（2026-11-13/14，一期/二期）：`pkg/tools/render_ui.go` 的批次门（单 surfaceId 门、delta-local 检查集）加严后，历史回放与折叠一律按现行门执行——混 surfaceId/缺 surfaceId 的坏批次回放**整批丢弃**，一期门加严前发布的坏批次不再部分渲染（生产窗口约一天，趋近零暴露；`docs/design/2026-11-14-a2ui-phase2.zh.md` §6.2 登记）。同步上游改 render_ui 门或 `RenderUIHistoryFold` 时，不要按"部分渲染更友好"放松回放口径。


## 16. Agent Plugins Spec 1.0 兼容客户端 + launcher 管理（2026-09-19）

- 规范客户端核心（`pkg/agentplugins`，**只 import 标准库**——import 环硬约束）：manifest/mcp.json 封闭校验、§4.1 路径遏制（EvalSymlinks 最近存在祖先）、§7.1 平铺技能发现、§9.2 单遍占位符展开、三处 §7.2.1 MUST（`./` command 绝对解析、缺省 cwd=插件根、PLUGIN_DATA 启动前创建）、保留名守卫（插件名 `data`/`registry.json` 拒绝）。CLI：`limulus plugin install/remove/list/enable/disable/validate`。
- gateway 桥接：`pkg/agent/agent_mcp.go` 的 `mergePluginServers`（**合并必须先于空判**，用户零 MCP 配置时插件 server 仍生效；用户同名键赢）、`pkg/mcp/manager.go` 的 `injectPluginEnv`（PLUGIN_ROOT/DATA 最后写并删大小写变体）+ `cmd.Dir`；技能侧 `pkg/skills.AppendPluginRoots`（gateway `context.go` 与 launcher `api/skills.go` 共用，plugin root 平铺发现委托 `agentplugins.DiscoverSkills` 单一实现）。
- launcher 管理（`web/`）：`/api/plugins` 五端点（GET 列表=ScanPlugins+registry 合并视图 / install / validate / PUT enabled / DELETE，`{name}` 过 `ValidatePluginName`+保留名双守卫）、`/plugins` 页面（zh/en）、MCP 页只读 pluginServers 段、skills 页插件 badge（删除按钮 workspace-only 是既有语义，天然禁删）。
- 同步上游注意：`ensureMCPInitialized` 空判用合并后配置（不要按上游"空配置即早退"修回去）；`MCPServerConfig.Dir/PluginRoot/PluginData` 为 fork 增量字段；`ScanPlugins`/`AppendPluginRootsFrom` 为 fork API。测试锚点：`TestPluginMCP_*`、`TestPluginEndToEnd*`、`TestScanPlugins`、`TestAppendPluginRoots`、`api/plugins_test.go` 全套。
- 设计/计划文档：`docs/design/2026-09-19-agent-plugins-client{,-design}.md`（客户端）、`docs/design/2026-09-19-agent-plugins-launcher{,-design}.zh.md`（launcher）；一致性矩阵 `docs/agent-plugins-conformance.md`。

## 17. 概念地图：命名易混淆处（2026-09-20，源自架构体检 P2-9）

代码里同名概念多，不熟悉时容易混淆。本节是权威对照；**不改包名/文件名**（重命名会破坏 100+ import 点并撞上游同步成本），用文档消除困惑。

### 三个「会话之家」

| 路径 | 角色 |
|---|---|
| `pkg/memory` | 会话持久化**底层存储**：`Store` 接口 + JSONL 追加式实现（消息/标题/元数据落盘与读取）。被 session / agent / web 三方引用，**非死代码**。 |
| `pkg/session` | 会话**管理层**：`SessionScope`/会话 key 解析/多 agent allocator + `SessionManager`，以 `metaAwareStore` 适配 `pkg/memory`，对 agent 提供按 scope 的会话视图。自身不存数据。 |
| `pkg/agent/sessions/` | **运行时数据目录**（gitignore，非代码）：网关跑起来后 JSONL 会话文件落在这里。 |

### 三代上下文管理器（同包共存，均为活代码）

`resolveContextManager`（`turn_coord.go`）按 `agents.defaults.context_manager` 选择，未配置/未知名/工厂失败均**回退 legacy**（本部署显式配了 `seahorse`）：

| 文件 | 角色 |
|---|---|
| `pkg/agent/context_manager.go` | `ContextManager` 接口（Assemble/Compact/Ingest/Clear）+ 注册表 |
| `pkg/agent/context_legacy.go` | legacy 实现（代码默认）：滚动摘要；seahorse 关闭时的回退路径 |
| `pkg/agent/context_seahorse.go` | seahorse 树上下文引擎（本部署主用；§14 压缩异步化/使用率门槛都发生在这条路径） |
| `pkg/agent/context.go` | ⚠ 同名不同物：`ContextBuilder`——系统提示词组装（身份/技能/记忆/项目文档注入），与 ContextManager 策略选择无关 |

### 双总线

| 包 | 角色 |
|---|---|
| `pkg/bus` | **渠道消息总线**：IM 渠道（feishu/discord/…）进出站消息路由、流式代理（StreamDelegate）、背压 |
| `pkg/events` | **运行时事件总线**：进程内组件观测事件，与消息路由无关（见其 doc.go） |

包级角色注释已固化在 `pkg/memory/doc.go`、`pkg/session/doc.go`、`pkg/bus/doc.go`（`pkg/events` 本就有 doc.go）。

## 18. 飞书流式卡片 bug 修复五件套（2026-10-04）

排查/评审/修复全程见 `docs/design/2026-10-04-feishu-streaming-card-bug-review.zh.md`（含故障链、决策表与复现方法）。五项：

- **B1 超长答案必封卡**：最终回答组合内容（灰字轨迹+答案）超过卡片预算（24KB）时 rune 安全截断 + 尾注，余量经 `channels.SplitMessage`（4000 rune/段）由 `deliverCardOrText`（卡片→纯文本降级）best-effort 补发；封卡被拒时降级重试**最小封卡**（无面板 + 12KB 硬预算，必定 ≤ 30KB）；Cancel 同样带预算但不补发；refresh 卡答案快照同步 clamp（仅显示层，打字机元素仍收全文）——彻底消除「卡片永久转圈 + 用户零反馈」形态（该形态源于 visible-error 双重抑制的隐含前提「卡片已封」在超长答案路径上失效）。
- **B2 streams map 会话身份**：①止血——TTL（2min）拒绝复用且旧卡未封时，`BeginStreamForSession` 异步 `CancelWithReason("superseded")`（文案「已被新任务取代」，空卡走既有删除）封旧卡；Finalize/Cancel 的 map 删除改 `CompareAndDelete`（CAS，只删自己的条目）。②结构——新增 `channels.SessionScopedBeginStreamer` 可选能力接口，`Manager.GetStreamer`（含 splitMarker 的 re-begin 闭包）传递 sessionKey，feishu 复用矩阵：同会话新鲜→复用；异会话新鲜→新卡不动旧卡；陈旧（≥TTL）→新卡+异步封旧。默认 dims=`["chat"]` 不受影响；`dm_scope=per-channel-peer`/`per-peer` 下不再抢卡/丢答案。
- **B3 心跳不污染叙事轨**：新增 `bus.ToolStepKindProgress`；心跳改发 Progress 步（publisher 无名门禁同步放行）；feishu 渲染为面板尾部一条可覆盖灰色状态行（`ProgressNote`），不进叙事轨/不进时间线/不计标题统计（计入 hasPanelContent 防空卡误删）；lastAt 刷新 + 面板刷新保留（200850 keep-alive 不变）。
- **B4**：`truncateFeishuReasoning` 后缀改 `utf8.RuneCountInString`（字节冒充字数）。
- **B5**：图片 URL 正则改一层括号配平 + 禁空白（`((?:[^()\s]|\([^()\s]*\))+)`），同行多图不融合、含括号 URL 不再截断。
- 测试锚点：`TestFinalizeOversizedAnswerSealsAndSplits`、`TestFinalizeFallsBackToMinimalSealWhenCardRejected`、`TestCancelOversizedAnswerClampsInCard`、`TestRefreshAnswerSnapshotClamped`、`TestBeginStreamSealsStaleStreamer`、`TestFinalizeDeleteIsCASScoped`、`TestConcurrentTurnsGetDistinctCards`、`TestGetStreamerPassesSessionScope`、`TestProgressBeatDoesNotPinNarration`、`TestTruncateReasoningCountsRunes`、`TestSanitizeImagesWithParenURL`；httptest 假 Feishu 服务端（`newFakeFeishuServer`）沉淀为常驻测试工具。
- 遗留：pico/telegram 是否同型 B2 缺口待单独排查（若同病接入 SessionScopedBeginStreamer 即可）。

## 19. TUI 终端客户端（网关客户端型，2026-10-04；P2 完善 2026-11-07）

`limulus tui` 子命令：连接**运行中网关**的 `/pico/ws`（Pico Protocol），终端里的聊天界面。设计与实现对照：`docs/design/tui-client-design.zh.md`（协议映射/布局/指令集/分期）、P2 修订与新增能力见 `docs/design/2026-11-07-tui-p2-design.zh.md`（参考 pi 交互模式）。

- **`pkg/picoclient`**（新包，可独立复用）：Pico Protocol WS 客户端——Bearer 鉴权、指数退避重连（1s→5s 封顶）、`SetSessionID` 换会话重拨、`Events()` 输出无状态解码事件（`Decode`：kind/tool_calls/attachments/context_usage/usage/error/approval/ask/turn.status/catchup/seq，坏 payload 永不 panic）。纯传输层，turn 语义全部留在网关。**断线补发（P2）**：per-session `lastSeq` 游标随重连握手 `?last_seq=N` 呈现，服务端重放缺口；旧 seq 帧幂等丢弃（双保险）。
- **`cmd/limulus/internal/tui`**：bubbletea v2 应用。timeline（用户/thought 折叠块/工具行/工具反馈/答案打字机 dim 流式 + **终帧 glamour markdown**）、statusbar（连接态/session/模型/ctx 用量/生成中 spinner/只读态）、composer、progress_note 覆盖式状态行（不入时间线，防"假完成"）；快捷键 Enter/Esc(停止)/Ctrl+C(生成中先停回合，双击退出)/Ctrl+N(新会话)/Ctrl+O(思考折叠)/PgUp/PgDn/Ctrl/L；本地命令 `:help :q :stop :new :clear`，`/` 前缀直通服务端命令。会话 ID 持久化在 `~/.limulus/tui_session`（0600，只存 ID 不存 token），`--new`/`--session`/`--gateway-url`/`--token` 可覆盖。
- **P2 新增（2026-11-07，参考 pi 交互）**：① `/` 与 `:` 命令 fuzzy 补全浮层（fuzzy.ts 移植 + `commands.BuiltinDefinitions` 数据源，含子命令两级）；② 会话选择浮层（Ctrl+S，sessions 目录全量扫描 + 渠道徽标 + 只读非 pico 会话；同 id 重拨靠 last_seq 重建漏帧）；③ 帮助浮层（?/:help：快捷键 + `:` 命令 + `/` 服务端命令总表）与用量浮层（:usage）；④ 模型浮层（:model 无参，清单取 config agents 模型并集，选中合成 `/switch model to`）；⑤ 复制（Ctrl+X/:copy [n]，`tea.SetClipboard` OSC52）；⑥ 工具输出展开（Ctrl+T，diff 行着色）；⑦ ↑/↓ 输入回溯（单行时）；⑧ 鼠标滚轮（MouseModeCellMotion，Shift+拖选文本）；⑨ 审批卡/问询卡渲染（v1 payload + v0 文本兜底 + 回执封存，文案对齐 approval_hook/ask_user 锁定契约）；⑩ Item 级渲染缓存（长会话不再每帧全量重渲）。`:` 命令集终版：help/quit/stop/new/clear/ls/model/status/context/title/reload/usage/copy/raw。
- **P3 新增（2026-11-07 晚，docs/design/2026-11-07-tui-p3-design.zh.md）**：①问询答题浮层——ask 卡到达自动弹出（无其他浮层时），步进式状态机移植 web ask-flow.ts（单选即选即进/多选 toggle+确认行/其他…自由文本/无选项题直接输入/回顾回改/未答禁提交），字母 A–F 快选，「你决定」发与 web zh.json 锁定一致的委托文案；Esc 最小化、`:ask` 重开；回答按协议拼装（多题每题一行、内嵌换行压平、单题原文）。②外部编辑器 `Ctrl+G`：$EDITOR→$VISUAL→notepad|vi，Windows 经 cmd /c（.cmd shim），存盘退出回填 composer（去 BOM/尾换行，不自动发送）。③bell：typing.stop 且终端失焦（tea.Blur/FocusMsg 跟踪，未知=响）或审批/问询卡到达时写 `\a`。④图片粘贴 `Ctrl+V`：Windows PowerShell GetImage→临时 PNG；macOS osascript «class PNGf» hex；Linux wl-paste/xclip 按型探测；>20MB 客户端拦（服务端 DefaultMaxMediaSize）；dataURL 走 message.send media；本地回显用户块 📎。
- **P4 布局一致性（2026-11-07 深夜，docs/design/2026-11-07-tui-p4-pi-layout-design.zh.md）**：**默认主屏滚动模式**（pi TuiMainScreen 同款）——View 只含活区（未提交尾部 + editor + pi 式两行 footer），终态 item 经 `tea.Println` 提交泵沉淀进终端 scrollback（`State.CommitIndex` 边界；流式项不提交不阻挡；turn 结束/活区溢出触发），切会话/:clear/历史重建走 `tea.Sequence(ClearScreen, 头部, commitAll)`；`--fullscreen` 保留 P1–P3 的 alt-screen 路径（viewport 滚动/鼠标）。布局对齐 pi：顶部 statusbar 删除（信息并入 footer L1=网关·标题·连接态 dim、L2=↑↓·ctx%+右对齐 model/spinner）、启动头一次性打印（brand+版本+一行提示）、thinking 折叠标签改「Thinking…」。键位对齐 pi：**Ctrl+O↔Ctrl+T 对调**（O=工具输出、T=thinking）；**Ctrl+C 改为清空输入框/双击退出**（不再停止回合——停止只走 Esc）；新增 Ctrl+D 空输入退出；主屏下 PgUp/PgDn/滚轮归终端原生。已提交行不可变（pi 同款约束，帮助注明）。
- **零服务端改动**：不碰 `pkg/channels/pico` 服务端、agent、commands（只读引用）；fork 的 steering/busy/封口/watchdog 语义经网关天然继承。web 与 TUI 同会话同时在线可用（pico 渠道多连接广播）。
- **依赖**：新增 charm v2 全家桶（`charm.land/bubbletea/v2`、`bubbles/v2`、`lipgloss/v2`、P2 起 `glamour/v2`，与既有 lipgloss v1 共存）；`github.com/charmbracelet/x/cellbuf` 升至 v0.0.15（lipgloss v2 链路要求，新 ansi v0.11.8 不兼容旧 cellbuf）；**go 指令升至 1.26.0**（bubbletea v2 要求，本机工具链 go1.27.0，Linux 部署机需 ≥1.26 或 GOTOOLCHAIN=auto）。
- 测试锚点：`pkg/picoclient` 的 `TestClient_EventSequence`（对假 WS 服务端的整 turn 事件序列）、`TestClient_AuthBearer`、`TestClient_AuthRejectedKeepsReconnecting`、`TestClient_Reconnect`、`TestClient_Send`、`TestDecode_*`（tool_calls/progress_note/placeholder/legacy thought/error/坏 payload 不 panic）、P2 起 `TestClient_LastSeqReplayAndDedup`（重连携带 last_seq）/`TestDecode_ApprovalAskSeqTurnStatusCatchup`；`internal/tui` 的 `TestState_*`（turn 生命周期/progress_note 不入时间线/steering/error 移除 pending/delete/usage 捕获/审批问询卡与回执封存/turn.status/catchup/输入历史）、`TestView*`（布局不变量：浮层叠绘不改变全屏高度、窄终端宽度约束）、`TestFuzzy*`/`TestCompletion_*`/`TestOverlay*`/`TestListSessions_*`。构建须带 `-tags goolm,stdjson`（本机无 libolm，见 Windows 构建技能）。

## 20. 长会话空响应修复四件套（2026-10-04 晚）

根因链：配置 `context_window` 虚高 → 所有压缩门信任它永不触发 → 原始历史超出模型真实窗口 → 上游返回 200 + 空 choices → 解析层把空补全当合法答案静默成功（不重试、不轮换 fallback）。四项修复：

- **C1 空补全显式报错**：`common.ParseResponse` 空 choices 改返回 `common.EmptyCompletionError`（原静默返回 `Content:""+FinishReason:"stop"`）；`openai_compat` 流式路径在流结束无 finish_reason 且无内容/工具调用/推理时同样报该错；`anthropic_messages` 原生解析器与 `anthropic` 官方 SDK provider 在无 content block 且无 stop_reason 时同样报该错——显式 finish/stop 的合法空回答不受影响。`providers.ClassifyError` 将其分类为 `FailoverOverloaded`（可重试 + 轮换 fallback 链）。流式侧 `tryConfiguredStreamingLLM` 失败且无可见输出时本来就回落非流式链，天然衔接。
- **C2 配置窗口钳制**：`agents.defaults.context_window` 超过 256k 时在 `NewAgentInstance` 构造时钳到 256k 并告警；`trust_configured_context_window: true` 可豁免（真大窗口模型用）。钳制在构造期生效，所有下游门（proactive 预算、post-turn 使用率门、seahorse condensed、Assemble budget）自动继承。**显示与门控分离（同晚补充，2026-10-05）**：钳制只影响门控；`AgentInstance.DeclaredContextWindow` 保存钳制前的声明值，`bus.ContextUsage.TotalTokens`（飞书卡片 📦 上下文、pico/web 用量、`/context`、`/status` 的唯一数据源）用它——UI 展示模型声明的窗口，门控按保守钳制值工作，两者不再互相劫持。
- **C3 压缩预算统一**：新增 `AgentInstance.CompactionBudget()`（窗口 − max_tokens 输出预留），三处 `CompactRequest.Budget` 调用点（proactive/retry/finalize 调度）从传原始窗口改传此值——此前 seahorse 引擎的 condensed 阶段比较条件 `tokensBefore > budget` 用窗口当预算恒假，condensed 压缩不可达。同时 `shouldCompactNow` 门改用 `HistoryTokens`（与 seahorse 引擎的 history-only 计数同基准；原用 UsedTokens 含 system+tools，双计导致门比引擎晚 ~3 倍触发）。
- **C4 空补全路由到压缩而非原样重发**：`CallLLM` 重试循环中 `EmptyCompletionError` 在有历史可压时并入 context-error 分支（压缩历史后重试），不走普通 transient 重试——200+空响应几乎总是超限的静默形态，重发相同 payload 只会得到同样的空。NoHistory 回合（无历史可压）保留 transient 重试（网关抖动场景）。修复前空补全走 transient 分支重发 2 次 → 全空 → turn 失败；修复后第一次空即压缩自愈。配套：`FallbackExhaustedError` 增加 `Unwrap()`（errors.Join 各 attempt 错误）——否则多候选全空时错误链断在聚合层，`errors.As` 探不到 `EmptyCompletionError`，C4 只覆盖单候选路径；附带收益是 `ClassifyError` 对聚合错误从 message 字符串匹配（`(reason=overloaded` 恰好命中 overloaded 模式）变为结构化穿透，分类更准。
- 测试锚点：`TestParseResponse_EmptyChoices`（改断言报错）、`TestClassifyError_EmptyCompletion`、`TestFallbackExhaustedError_UnwrapEmptyCompletion`（聚合穿透）、`TestProviderChatStream_EmptyStreamReturnsError`、`TestProviderChatStream_LegitimateEmptyContentStillSucceeds`、`TestParseResponseBodyEdgeCases`（anthropic 原生空+无 stop_reason 报错）、`TestParseResponseBody_EmptyCompletionErrorType`、`TestParseResponse_EmptyCompletion`（anthropic SDK 同款）、`TestNewAgentInstance_ContextWindowClamp`（含 DeclaredContextWindow 断言）、`TestComputeContextUsage_TotalTokensDeclared`（显示/门控分离）、`TestAgentInstance_CompactionBudget`、`TestShouldCompactNow`（改 HistoryTokens 基准）、`TestPipeline_CallLLM_EmptyCompletionCompactsAndRetries`（C4 单候选端到端：空补全触发 Reason=retry 压缩且第二次恢复）、`TestPipeline_CallLLM_EmptyCompletionFallbackExhaustedCompacts`（C4 多候选全空 → 聚合错误穿透 → 压缩自愈）。`TestCreateProviderFromConfig_UserAgent`：anthropic 子用例改用 OpenAI 格式 stub、anthropic-messages 子用例保持原生格式（两者此前都依赖空响应静默成功的假绿）；`TestParseResponse_TextOnly`（anthropic）补 stop_reason、`TestProvider_ChatUsesTokenSource` 的 stub 改为可累积的 SSE（同为被防护揭穿的假绿）。
- 上游同步注意：上游若引入真实窗口探测/配置校验，可替代 C2 的静态钳制；`trust_configured_context_window` 是本 fork 转义口，同步时保留。C4 改动集中在 `pipeline_llm.go` 重试循环的 `isEmptyCompletion` 判定与 `FallbackExhaustedError.Unwrap`，同步上游重试循环/fallback 聚合错误改动时注意保留。

## 21. 工具调用学舌根治链（2026-10-05）

事故形态：模型把 `[tool_use: name, args: ...]` 等存储标记行当正文复述（MiniMax-M3 实拍整条答案全是标记行），而非走真实工具调用通道。三层防线，前两层为治本：

- **根治层：切断上下文污染源（本日第二批）**。根因不是模型任性，是它每轮都在自己的上下文里看到标记行——seahorse 存储带 Parts 的消息时 content 列存 `partsToReadableContent` 派生的标记行，回放（`seahorseToProviderMessages`）原样带回 Content 又同时重建 ToolCalls，双重喂给 LLM；摘要链路（`formatMessagesForSummary`/`truncateSummary`）把标记行喂给摘要模型，摘要再长期回灌。四刀：
  - **存储补正文**：`providerToSeahorseMessage` 给"文本+工具调用/媒体"消息补 text part（此前正文在 Parts 路径下直接丢失；tool_result 消息文本本就在 part 里不补；纯文本消息保持无 parts 形态，bootstrap parts 匹配对存量行稳定）。
  - **回放去标记**：`seahorseToProviderMessages` 对带 Parts 消息 Content 只从 text part 重建；存量行（无 text part）回退到 content 列去过滤标记；assistant 消息额外过一遍 `stripToolCallParrot`（学舌答案存原文、但回放必须断自我强化循环）；user/tool 消息保持原样（用户引用格式合法、工具输出是事实）。**副作用（有意）**：含"文本+工具调用"消息的存量会话首次 bootstrap 时 parts 不匹配触发一次 delta 重建（"history edit detected" 路径），从 JSONL 重灌即自愈。
  - **摘要三处净化**：`pkg/seahorse/marker_sanitize.go` 的 `sanitizeToolMarkers`（标记行→散文：`tool call bash, args: …`）挂 `formatMessagesForSummary`（摘要输入）、`truncateSummary`（无 LLM 兜底）、`FormatSummaryXML`（装配出口——存量脏摘要读取时自愈，免 DB 迁移）；三个摘要 prompt（leaf/aggressive/condensed）各加"绝不复现方括号标记"禁令。
  - **系统提示护栏**：`toolUseSystemPromptRule` 追加"工具调用只走真实工具调用通道，正文里绝不写 `[tool_use:`/`[tool_result` 行；写了也不执行会被丢弃"。
- **自动重试层**：`pipeline_llm.go` 直答路径检测"过滤后为空且原文非空"（纯学舌答案）时，丢弃草稿、以纠正指令自动重发一次（`parrotRetryDirective`，与截断续写同款 request-view-only 模式，`turnExecution.parrotRetryUsed` 保证至多一次）；再犯才回落到拦截说明。活体卡片上可能瞬时看到学舌文本（流式 chunk 本就直出），封板时被最终答案整卡替换。
- **显示防线（前批，96d97a3e + 1aae0f92）**：`stripToolCallParrot` 剥离显示文本中的标记行（围栏豁免、会话历史存原文）；纯学舌响应整条不外发，seal 显示 `parrotOnlyAnswerNote` 拦截说明；截断答案自动续写（`answer_continuation_limit`，nil=3）。
- 测试锚点：`TestProviderToSeahorseMessage_TextPart`、`TestSeahorseToProviderMessages_ReplayContentClean`（六子用例含存量行/新建行/user 引用/tool 输出）、`TestParrotOnlyAnswerAutoRetry`、seahorse 侧 `TestSanitizeToolMarkers*`、`TestFormatMessagesForSummary_SanitizesMarkers`、`TestTruncateSummary_SanitizesMarkers`、`TestFormatSummaryXML_SanitizesMarkers`、`TestSummaryPromptsForbidMarkers`；显示层锚点在 `parrot_outbound_test.go`。
- 上游同步注意：回放 Content 从 text part 重建是 fork 语义（上游/旧行为是 content 列原样透传），同步 seahorse 存取改动时保留；`sanitizeToolMarkers` 的三处挂载与 prompt 禁令同理；`toolUseSystemPromptRule` 的追加句与 parrot 重试块（`pipeline_llm.go` 直答路径、在截断续写判定之前）不要按上游"修"掉。
- 品牌层重设计（2026-10-05，§22）：产品显示名与图标改为 Limulus/鲎，但 binary 名 `limulus`、go module、`~/.limulus`、systemd 链路**全部不变**；上游同步时品牌字符串分散在 `pkg/env.go`、`cmd/limulus/`（main/cliui/version/tui）、`web/backend/`（main/i18n/winres）、`web/frontend/`（index.html/public 资产/locale）——冲突时以 fork 品牌为准重放；图标二进制资产冲突直接跑 `scripts/gen_brand_icons.ps1` 重生成（勿手改二进制）。

## 22. 品牌层重设计：Limulus · 鲎（2026-10-05）

产品显示名从 PicoClaw 改为 **Limulus**（鲎，4.5 亿年活化石、蓝血、扛过五次大灭绝——7×24 daemon 的图腾；「鲎 hòu」谐音「后」），CLI Logo 从 🦞 改为「鲎」。**仅品牌层**（历史决策；2026-12-03 起该范围已被 §31 全面更名取代）：binary 名 `picoclaw`、go module 路径、`~/.picoclaw` 配置目录、systemd 链路当时保持不变（改名越深 upstream merge 冲突越大，当时用户确认此范围）。

- **视觉**：俯视鲎形几何剪影（穹顶头胸甲 + 铜橙复眼 + 负空间心区脊 + 腹甲侧刺 + 尾剑），鲎蓝渐变 `#38BDF8→#0C4A6E` 方圆底；≤20px 切简化版（穹顶+粗尾剑）。复眼用铜橙 #FB923C 是叙事彩蛋（鲎蓝血来自含铜血蓝蛋白）。
- **资产生成**：`scripts/gen_brand_icons.ps1` 单一真源——几何定义在脚本顶部，同源写出 SVG 母版（`assets/brand/limulus.svg`/`limulus-mini.svg`）并 WPF 光栅化全部 PNG/ICO（含 favicon 全套、launcher 托盘/EXE 图标、`logo_with_text.png` 横版标），零外部依赖。改几何只需改脚本重跑。`favicon.svg` 由 90KB base64 位图包装换成 ~1KB 真矢量。
- **触点清单**：`pkg/env.go`（Logo/AppName）；CLI banner（`main.go`/`cliui` status/onboard/version、`version/command.go`）；TUI 品牌（`tui/render.go`/`app.go`）；agent 身份（`context.go` 系统提示词头、`prompt.go` kernel 描述、`cmd_start.go` 问候、`workspace/` 的 AGENT/SOUL/SKILL 模板）；web 前端（`index.html` title、favicon 六件套、`site.webmanifest`、i18n locale、setup-wizard、roleAssistant）；launcher（`web/backend/main.go` appName、`i18n.go` 中英文案、`winres.json`、`setup.iss`、desktop 文件）。
- **刻意保留**：命令名语义（`limulus doctor`/`limulus agent -m` 示例、topicPrefix 默认 `/limulus`、`~/.limulus/workspace` 路径）、web/README（上游文档）；2026-12-03 复查：`limulus.io`/`docs.limulus.io` 是本轮 sed 误生成的假域名（上游真站 picoclaw.io），已全部修正，前端 DocUrl/频道帮助链接改指 picoclaw.io。
- **踩坑记录**：Windows PowerShell 5.1 跑 WPF 脚本三坑——①无 BOM 的 UTF-8 脚本被当 GBK 解析（中文注释炸解析器），必须 UTF-8 BOM；②函数 `return $byte[]` 会被管道枚举，调用方拿到逐元素 Object[]（须 `return , $arr` 包裹）；③`RenderTargetBitmap(px,px,96,96)` 对 512 单位画布是**裁剪**不是缩放——正确做法 dpi=96×px/512。ICO 验证读目录项时 dwBytesInRes 在 +8、dwImageOffset 在 +12，别读反。

## 23. agentscope-go 借鉴四件套（2026-10-05）

评估"用 agentscope-go 整体替换 agent 底层"后确定的借设计清单（不换核心），设计与决策记录见 `docs/design/agentscope-go-borrowing-analysis.zh.md`（权限方向经确认**只补 Ask 层**、五模式引擎不借）。四项互不依赖，全部不改开放默认三件套：

- **① HITL 工具审批**（`pkg/agent/approval_hook.go`）：`hooks.builtins.approval` 内置钩子（builtinHookRegistry 的**第一个消费者**，此前该注册表 0 注册）。命中规则的调用暂停回合、向会话渠道发批准请求：**feishu 渠道渲染为原生交互卡**（三按钮 批准/本会话免问/拒绝，`channels.ApprovalPromptCapable` 能力接口，点击合成协议词走普通入站管线并即时封卡——与停止按钮 §7 同构，`feishu_approval.go`），其余渠道为文本提问（5s 独立超时）。阻塞等待 `/approve` `/deny`（中文别名 同意/拒绝）；**无交互通道的回合（cli/system/subagent/空，即 cron/心跳）Ask 命中立即拒绝**（DontAsk 特例化）；超时与回合中止同样拒绝（fail-closed）。审批回答在消息泵里**排在 steering 之前**路由（`agent.go`，turn-state 认领之前——孤儿协议词丢弃+回执），不进模型上下文；回答必须整条消息即命令本身，且须来自提问的同一 chat（M1）。**会话内免重复**：`/approve always`/`总是允许` 把命中规则提升为会话级自动放行（内存 + 6h TTL，重启失效；deny 无 always）。规则来源两种（可并用）：显式 `ask_patterns` 正则（`tool:` 前缀匹配工具名，其余匹配 exec 命令串）；或 **`inherit_exec_deny_patterns: true` 单清单配方**——整表继承 `tools.exec.custom_deny_patterns` 作 ask 规则（命中走审批而非 exec 硬拒；exec 侧 `enable_custom_deny_patterns` 应为 false，否则批准后仍被硬拒，挂载告警；坏正则跳过并告警）。另支持 `hard_deny_patterns` 命中即拒地板（不询问、会话规则不可豁免）。挂载时 `HookManager` 的全局审批超时自动抬高到不低于钩子自身超时（默认 5 分钟）。配置文档：configuration.zh.md「工具审批门禁」。
- **② 模型自主压缩 `compact_context`**（`pkg/agent/compact_context_tool.go`，seahorse 引擎下注册、与 short_expand 同列——诚实文案里的 short_expand 回读承诺只在 seahorse 下成立）：工具不直接改写历史（那是 split-turn 要规避的场景），只置 `turnState.compactContextRequested` 原子标志，由现成检查点 `compactBeforeLLMCall` 以 force 语义消化（未超窗也执行 Compact→Assemble，reason=`model_tool_request`）——不加第七条压缩机制。阈值 `compact_tool_trigger_ratio`（默认 = 使用率门一半 0.375，钳到 ≤ 全门槛）；每回合至多 2 次；**诚实性原则**：未达阈值/用量不可估时如实回复"未压缩、无内容丢失"。附带：split-turn 与 legacy 摘要 prompt 升级为五字段结构（任务目标/当前状态/已完成/关键发现/下一步与需保留上下文，对齐 agentscope schema）；seahorse 摘要 prompt 不动（其纯文本约定与 short_expand 咬合）。
- **③ 输出 offload 泛化 + 上下文图片上限**：`ApplyOutputBudgetWithOffload`（`output_budget.go`）——任何工具输出触发预算截断时，原文落盘 `<workspace>/tmp/tool-output-*.log` 并附 `Full output: <路径>`（exec 的 `persistFullOutput` 收编为共享 `PersistOutputFile`；落盘失败退回纯截断，never-worse）；registry 增加 `workspaceDir`（`SetWorkspaceDir`），同步出口与异步回调（`pipeline_execute_loop.go`）两路都走 offload。`resolveMediaRefs` 增加 `maxImages` 参数（配置 `agents.defaults.max_context_images`，默认 8、负数不限）：当前 turn 工具结果图超出上限时**最旧的**退化为 `[image:/path]` 标签（load_image 可回读），路径标签本就无条件注入。
- **④ checkpoint 契约注释**：`restart_recovery.go` 头注补"工具副作用跨崩溃非 exactly-once"显式契约与 marker schema 版本单向门（只借文档，不做恢复续跑——理由见借鉴分析 §四）。

测试锚点：`TestApproval_*`（EmptyPatternsNoBehaviorChange / Hook_AskPatternMatches / Hook_TimeoutFailsClosed / NoInteractiveChannelDeniesImmediately / HardAbortReturnsImmediately / Reply_RoutedBeforeSteering / MountWiringAndTimeoutBump，`approval_hook_test.go`；另有 Hook_BareToolPrefixRejected，回复来源校验与"命令+尾随内容不当作回答"并入 Reply_RoutedBeforeSteering）、`TestCompactContextTool_*`（HonestNoOp / PerTurnThrottle / ForcesNextBoundaryCheck / DoesNotConflictWithSplitTurn，`compact_context_tool_test.go`）、`TestOutputBudget_OffloadsTruncatedOriginal` / `TestOutputBudget_OffloadFailureFallsBackToTruncate`、`TestMediaRefs_CapsCurrentTurnImages` / `TestMediaRefs_CapIgnoresOversizedImages`（`agent_media_test.go`）、config `TestGetMaxContextImagesDefaults`。评审收口（M1 来源校验/M2 超时锁纪律/M3 落盘清扫/L1/L2/L3/L5/N1/N2/N3）见借鉴分析实施状态。

## 24. 按模型上下文窗口 context_window（2026-10-08）

远端 Linux 机事故驱动：`agents.defaults.context_window=1M + trust_configured_context_window` 为 MiniMax-M3 配置，当天 `/switch` 到 MiniMax-M2.7-highspeed（真实窗口 ~204k 级）后窗口不跟随——上下文窗口只在 agents.defaults 一层（`ModelConfig` 无此字段），所有压缩门与 400 后压缩重试的预算继续按 1M 规划，长会话直接撞服务端 400（`context window exceeds limit`，错误码 2013），且压缩重试因"169k 远未超 1M"完全空转（日志零 trim 记录）。修复：`ModelConfig` 增加 `context_window`（fork feature，与 `trust_configured_context_window` 同族）：

- **min 解析**（`instance.go` `applyModelContextWindowCap`）：生效窗口 = `min(agent 级窗口 [先经 256k 钳制/trust 处理], 条目值)`，门控（`ContextWindow`）与显示（`DeclaredContextWindow`，📦 卡片的 total 来源）同步收紧。min 语义 = 条目只能收紧、不能抬高 ceiling——未设条目的模型（如 M3）继续按 agent 级 1M 工作。构造期经 `resolvedCandidateModelConfig` 解析条目（与 swap 同一条路径，raw provider/model 引用口径一致）。
- **切换跟随**（`agent_command.go` `swapAgentModelLocked`）：`/switch`、`/new`（重置默认模型）、重启恢复（`restoreInterruptedModel`）三条路径共用 swap，切换后按新条目重算窗口；`AgentInstance` 新增 `baseGatingWindow`/`baseDeclaredWindow` 保存钳制后、cap 前的 agent 级基准（手工构造的测试 agent 基准为零 → 跳过跟随）。锁纪律不变：swap 只在 TryLock 成功（无活跃 turn）时运行，字段读写与既有 Model 字段同待遇。
- **CompactionBudget 重绑**：`CompactionBudget` 由构造期闭包改为构造后绑定的 `liveCompactionBudget` 方法（读当前 `ContextWindow`/`MaxTokens`）——闭包捕获构造期局部变量会把切换后的窗口钉死在旧值。
- **并发契约（同日评审收口）**：窗口字段从"构造后不可变"变为"swap 可变"后，turn 读锁之外的裸读点全部改走读锁快照——`snapshotContextWindow`/`snapshotCompactionBudget`（instance.go）、`snapshotContextUsage`（context_usage.go），覆盖 idle 压缩扫描器、`/context` 命令（GetContextStats）、legacy 异步摘要（maybeSummarize/summarizeSession）；`shouldCompactNow` 改为预算入参（不再读 agent 字段），finalize 内的 in-turn 调用方传 `CompactionBudget()`、idle 传快照。**turn 内调用方必须保持直读**（runTurn 全程读锁已覆盖），嵌套 RLock 会与 `Close()` 的阻塞写锁互锁。取锁纪律依据：swap 三入口均 TryLock，唯 `Close()` 是阻塞写锁（关机路径）。
- **多 key 展开**：`expandMultiKeyModels` 的 primary 与虚拟条目都携带 `ContextWindow`。
- **范围**：只作用于**当前主模型**条目；fallback 候选/轻量路由/图像模型的条目值不参与 min（fallback 中途切换的小窗口模型由既有溢出兜底路径处理）。`Validate` 拒绝负值。
- 测试锚点：`TestNewAgentInstance_PerModelContextWindow`（min 语义/预算派生/不能抬高）、`TestNewAgentInstance_PerModelContextWindowClampInterplay`（钳制先于 cap）、`TestNewAgentInstance_PerModelContextWindowHeuristic`（推导窗口同样折叠）、`TestSwapAgentModelReCapsContextWindow`（切换跟随 + 预算重绑 + 切回还原）、`TestSwapAgentModelVsUnlockedWindowReads`（swap 与异步读的并发契约，-race 下必须干净——Windows 本机 cgo 损坏跑不了 -race，Linux/CI 上生效）、config 侧 `TestModelConfigContextWindowJSON`（JSON 标签/负值校验）与 `TestExpandMultiKeyModels_CarriesContextWindow`。
- 上游同步注意：`pkg/config/config_models.go`（§29 拆分）的 `ModelConfig.ContextWindow`、`instance.go` 的 `applyModelContextWindowCap`/`baseGatingWindow`/`liveCompactionBudget`、`agent_command.go` swap 内窗口重算块——均为 fork 行为；上游若改 `swapAgentModelLocked` 的字段搬运清单或 `NewAgentInstance` 的窗口推导，同步时保留 per-model min 与预算重绑语义。

## 25. Octop 借鉴七件套（2026-10-12）

调研 `TencentCloud/Octop`（平台层）+ `octop-harness`（引擎层，浅克隆）后的定向借鉴，设计与取舍全文见 `docs/design/octop-borrowing-analysis.zh.md`。不搬中断-检查点模型与 deepagents 中间件框架；借协议语义层与用户面：

1. **CJK 感知 token 估算**（`pkg/tokenizer/estimator.go`）：CJK ≈1.6 字/token vs 拉丁 4、JSON 3、图片 1600/其他媒体 400（旧平铺 2.5 字/token 对纯中文低估 ~36%，压缩门系统性偏晚）；同步校准钉死旧值的测试（行为修正非回归）。**校准注意**：latin 从 2.5 改 4.0 使纯英文会话估算变小 ~37%，压缩门随之**延后**触发（方向与 CJK 修复相反）——CJK 门提前是修复目标，latin 门延后是准确性换保守性，溢出兜底（forceCompression/CompactUntilUnder）仍在。**媒体分型口径**：图片 1600 命中 `data:image/` 前缀与带扩展名的引用；`media://<uuid>` 存储引用本身不带 mime（在 store 元数据里，估算器够不着）按 400 计——存量图片引用的已知低估，记为后续项。
2. **拒绝带理由**（`approval_hook.go`）：`/deny <理由>` 尾随文本经被拒工具结果回注给模型；approve 仍整条严格匹配。跨语言回执契约不变。
3. **审批会话策略三档**（同上）：`/approve all`（全部允许）新增 allow_all 层，与既有 `/approve always`（规则提升）并列；6h TTL；硬拒绝恒在最前不被任何层绕过。2026-10-23 补：`/approve off`（撤销放行）随时清空两档（回执如实说明是否有清除）；群聊答案钉住触发审批的用户（ask_user §三-4 同策——直聊/无身份渠道放行，飞书卡点击带 operatorOpenID 同受比对）。审批卡与回执非终结：web 前端按 ask/approval payload 推导 progress_note 语义（卡在 wire 上**不打 kind**——TUI 等旧 pico 客户端把 progress_note 渲染为仅状态行，打 kind 会把卡从时间线抹掉）；回执带 pico 专属 `pico_kind=progress_note`（仅 pico 读）。等待审批/问询期间 web 不再误报"回合已完成"，作答后的继续生成保持忙碌态；等待用户输入期间前端卡死横幅抑制（未封存卡=活跃）。**不走通用 `message_kind`**——channel manager 把任何非空 message_kind 当辅助消息，在流式终结抑制窗口内会丢弃（飞书流式下丢审批卡=审批必超时，已规避）。
4. **/compact 手动压缩 + 上下文分段**（`cmd_compact.go`+`manual_compact.go`+`context_usage.go`）：四档契约（done/scheduled/nothing/busy）。空闲判定按调用方区分：命令 worker 自己的 Setup 占位符=空闲（同步执行、回报真实前后统计——修复"空闲永远误报 turn active"）；pump busy 分支见到任何在册状态=挂起。挂起语义=**等待回合状态释放后再压**（轮询有界 10 分钟，默认 legacy 引擎是 Get→Set 全量替换，turn 追加窗口内压缩会丢消息）。seahorse 引擎：manual 携带 keep-6 尾保护（`CompactInput.KeepTail`，octop §五 保留最近 6 条）；引擎侧零回收时如实报 nothing_to_compact；`TokensSaved`（引擎回收量）随 done 回复展示——JSONL 转录永不收缩，消息数差不反映引擎压缩。`bus.ContextUsage.Segments` 六段拆分（system_prompt/skills/tool_definitions/mcp/subagents/conversation，和恒等 UsedTokens，pico payload 含 segments）——MCP 膨胀一眼可见，web 环分段堆叠条。分段计量仍是**全量目录口径**（组装前预估，未含延迟化折扣），见 §25.5；分段快照仅随 live 帧下发（刷新后分段条复位，主百分比由下一帧恢复）——盖章持久化（Octop 的内存+消息盖章双持久化形态）列为后续项。压缩调用模型已审计（§五-3）：seahorse 摘要 LLM 在 manager 创建时静态绑定 agent 启动默认 provider+model（`providerToCompleteFn`，context_seahorse.go），`/switch` 不跟随；legacy 引擎 `/compact` 走 forceCompression 确定性截断不调 LLM——对照 Octop 的 composer→thread 粘性→fallback 链，个人部署无 composer 概念，有意从简。
5. **渐进式工具加载**（`tool_defer.go`）：MCP 工具数超阈值（默认 20，`tools.mcp.deferred_tool_threshold`，0/缺省=默认、**负数关**）时未加载工具以延迟引用进 LLM + `tool_search` 元工具按需装载；会话粘性；直调未加载工具自动装载回执 schema 重试（弱模型兜底）。**幂等保证**：`appendMetaToolDefs`（tool_search + ask_user 注入）在 BeforeLLM echo 路径重放不重复——provider 对重复工具名报 400，重复注入曾是 turn 杀手；拦截器门槛按 profile 过滤后的目录计数（与注入视图一致）。tool_search 元工具不受 allowlist 圈选限制（元工具例外，已注记）。
6. **turn_status 重连信号**（`turn_active.go`+pico 通道）：WS 连接建立首帧告知该会话是否有在跑 turn，页面刷新不再丢失回合状态（弱续流：收后续不补历史，JSONL 回放兜底）。REST session detail 同步补 `turn_active`（turnmarker 文件探测，与列表 Busy 同源）——WS 未就绪时的初始 hydrate 也能恢复转圈态（前端 loadSessionMessages 返回 turnActive，hydrate/切会话两条路径接 isTyping）；与 Busy 同源即同生命周期：崩溃残留由 restart recovery 的 clearInflightMarker 消费（恢复期间的新写入受存活保护），极端未消费残留下 WS turn.status(active=false) 有意不清 isTyping，转圈态可滞留至下一次交互——与 Busy 语义一致的已知取舍。占位符自带 channel/chatID（claim→runTurn 窗口内探针不盲区）；探针仅持各 turnState 短读锁，不碰模型状态锁。
7. **ask_user 结构化问询**（`ask_user.go`）：agent 被用户决策卡住时发起结构化问题（1-5 题×6 选项）并阻塞等待；作答路由先于 steering；超时/无通道=软失败（与审批 fail-closed 相反）；**等待期每 30s `touchActivity` 保活**（select 消费 keepalive ticker——stall watchdog 不误杀多轮问询）；超时发布 ⏰ 回执（前端封卡防幽灵卡）；作答/跳过回执文案区分（answered/skipped verdict）；回执带 pico 非终结标记、问询卡由 web 前端按 payload 推导非终结（作答后的继续生成保持忙碌态）；孤儿 `/skip` 消费并回执（不漏进模型上下文）；自由文本答案按 4000 rune 截断；永不形成审批策略。等待上限可配 `agents.defaults.ask_timeout_ms`（默认 10 分钟，0/缺省=默认）；waiter 带 resolved 标志：超时/中止判定后到达的迟到回复不再被消费或回执（流入 steering），与 deadline 同刻到达的回复优先于超时（先退役（resolved=true）后打捞缓冲——不是 drain-first：drain-first 是已废弃的旧顺序，先排空再立标志曾留下“回执说已收到、waiter 却超时”的双矛盾窗口，评审 P3-A 改为 retire-first-then-drain；审批侧 2026-10-23 同步照抄该模式）。web AskCard + IM 文本卡。

附带小件：deny 集补 `dd of=<块设备>`（无 if= 前缀漏网；**设备清单与 `>` 重定向规则对齐**——`/dev/null`、`/dev/zero`、`/dev/random`、`/dev/stdout` 等良性字符设备放行，issue #964 同口径，引号变体拦、`of=$VAR` 变量间接不可挡已注记）与 `kill -9/-KILL/-s KILL ... -1|1|0`（含 `--` 与杀自身进程组 0；2026-10-17 评审收口升级为**目标侧**：枚举信号拼写下任意 `kill <flags> -1|-0|1|0` 首目标必拦，`kill -l`/`kill -0` 探测放行；另加**目标兜底**第三规则——参数枚举为“除 `-l`/`-0` 外任意 token”，危险目标作为独立 token 即拦（2026-10-23 三轮评审：收尾锚定改为任意位置，终结符类扩为空白/引号/括号/逗号/反引号，闭合 kill 5 -1 123（PID 1/进程组作后续操作数）、kill -s segv -1 789、bash -c 'kill 123 -1'、( kill 123 -1 )、kill 5 -1 # c、目标后换行等旁路；残余缺口：首操作数裸 PID（kill 1 123 与良性 kill -1 123 不可静态区分）、变量间接）；output_clean.go` 增 API key 格式掩码（sk-/AKIA/AIza/hf_，`cat .env` 场景的第三方 key 不再进模型上下文，never-worse 守门保持；**截断落盘的全文文件同样先掩码**——否则"Full output: <path>"指回明文；超时 partial output 走同一清理管线；`--json`/`tee` bypass 维持有意——但 2026-10-23 评审后掩码无条件执行：bypass 只豁免“整形”清洗（ANSI/进度行/长行压缩），cat .env # nofilter 类命令不再能把明文 key 送进上下文；sk- 模式补 \b 前置边界（--task-…/desk-… 误掩消除），格式库新增 ghp_/xoxb-；后台会话 read 出口（executeRead）纳入同一管线）。。

审计结论（§八/§九，只读）：终结 assistant 消息已是先落盘后投递（Save 失败取消投递）；工具结果/流式增量为转发在前集中落盘——流式延迟换来的合理取舍，restart recovery 兜底可见性，不照搬 Octop 逐条提交。limulus 无 Overwrite 型重放源，consume-once 守卫（takeToolFeedbackMessage 族）已覆盖等价风险，无需 saw_tool_call 对。

上游同步注意：`estimator.go` 全文件、`approval_hook.go` 的 parseApprovalReply 结构体签名与 allow_all 层、`shell_guard.go`（原 shell.go，§29 拆分）defaultDenyPatterns 尾部新增规则、`output_clean.go` 的 MaskAPIKeys、`agent.go` busy 分支的 compact/ask 拦截顺序（审批 > stop > compact > ask > steering）、`tool_defer.go` 的 appendMetaToolDefs 幂等注入（BeforeLLM echo 路径两处调用）、`manual_compact.go` 的 worker/pump 双模式空闲判定与回合尾等待、`seahorse` CompactInput.KeepTail 与 compactLeaf 签名——均为 fork 行为，同步时保留。

## 26. 模块梳理与全仓加固（2026-10-31，v0.5.1）

> 方法：8 个并行评审代理逐模块只读分析（报告 docs/design/2026-10-31-module-review.zh.md），20 项 P0/P1 断言主评审亲自读码复核；实施后二轮独立评审交叉核实并当场修复（报告 docs/design/2026-10-31-code-review-report.zh.md，含实施记录）。四批次 + 修复轮共 16 提交，净删约 4000 行。

**批次一·死代码清理（净删 ~4000 行）**：整删 `pkg/agent/adapters`、`evolution/organizer+preview`、`utils/context.go`、agent legacy 事件层（Event 信封/SubscribeEvents/OnEvent）、`tools/toolloop.go` 传递性死链、`TruncateHead`（落盘掩码路径 `persistFullOutput(MaskAPIKeys(...))` 不受影响）、web/backend/model 包、前端 api/pico.ts；死导出群（steering 死 API、LLMPhase、registry GetDefinitions/GetSummaries/Count 等）；**6 个假旋钮删除**（discord mention_only、line webhook_host/port、onebot group_trigger_prefix、pico write_timeout、voice elevenlabs_api_key、elevenlabs 已迁 model_list）+ `toleratedLegacyNoopKeys` 叶名容错（存量配置继续加载、诊断不误报，下次保存自然蒸发）。

**批次二·断链修复**：spawn_status 此前永远空（唯一数据源零调用）——spawn/subagent 工具现同步注册任务生命周期（ack 回带 `task_id`），**且带 OriginChannel/OriginChatID 会话隔离**（spawn_status 按"发起会话"过滤，跨会话任务不互见——隔离一度在接线时被遗漏，修复轮 C-2 补回并钉回归测试）；`custom_allow_patterns` 语义钉死为"仅扩展程序化 allowlist"（测试 + 配置文档标注，不构成独立 allowlist）；`agent.llm.delta` 半接线诚实下线（payload/日志 case/hook kinds 映射/Kind 常量全删——逐 token 事件会淹没有限事件日志）；会话重命名 `PUT /api/sessions/{id}/title`（user 源永不覆盖、幽灵 ID 404 不产孤儿 meta）+ web 侧栏铅笔行内编辑；web 生成中显示停止按钮（发 `/stop` 走既有 busy 拦截序 审批>stop>compact>ask>steering）；error_classifier 504 入 transient 集（不再打死 fallback 链）+ classifyByMessage 补 429+配额语义优先提升 Billing（对齐 HTTPError 分支）；EvolutionConfig.MarshalJSON 补 cold/archive/delete_after_days（此前任何配置回写静默抹生命周期字段；0 值=取默认语义下 omitempty 无损）；AGENT.md frontmatter `maxTurns` 加载时告警未强制执行；subagent 参数收口：删 Temperature/MaxContextRunes 死管线（schema 未暴露/agent 侧转换丢弃）。

**批次三·运行韧性**：matrix sync 退避重启（稳定运行 10min 后失败重置退避——长稳后单次瞬断不等满指数天花板）；deltachat rpc 进程监护（EOF 后指数退避重 spawn、onRestart 重跑 ensureAccount；失败分支 killCurrent 收尸 + generation 代次标记防双监护）；whatsapp bridge 读循环断线重连（弃用告警指向 whatsapp_native）；anthropic_messages 错误通道改走 common.HandleErrorResponse（Retry-After/配额→Billing/256B body 上限恢复）；updater 非 github.com release URL 显式报错（此前静默回落 sipeed 上游 latest——供应链反噬）；**config 写锁三分收敛到 configWriteMu**（models.go 五处切换 + tools/pico/wecom/weixin/oauth 七个无锁 load-modify-save 加锁；`save*Binding` 重启路径在锁外执行——持锁经 startGatewayLocked→EnsurePicoChannel 二次加锁同把非重入 Mutex 是必现死锁，评审 C-1）；MQTT `tls_skip_verify`（*bool，nil=维持存量 skip）；telegram 流式节流改 rune 计数（CJK 提前 ~3 倍触发修正）；`/ready` 接入 channels 真实检查（配置渠道全停 503）。

**批次四·功能补缺**：**glob/grep 文件工具**（`pkg/tools/fs/glob_tool.go`/`grep_tool.go`，走既有 fileSystem 抽象、hostFs 每层过系统目录守卫；`**` 递归/元字符全转义/深度 24/匹配 200/文件 4000/单文件 8MiB 跳过、POSIX 绝对路径保留、rune 截断；`tools.glob.enabled`/`tools.grep.enabled` 默认开）；**`/drafts` 草稿审阅**（list/preview/accept/reject，consent-first；accept 复用冷路径 applyCandidateDraft 全套校验+回滚；WorkspaceID 过滤防共享 state_dir 跨 workspace；已 accepted 拒绝 reject）；**doctor MCP 探测**（复用 mcp.ProbeServer 同 transport/env 路径，逐 server 报可达性与工具数）；i18n 死键清理（18 组 ×5 locale）+ 移动端会话侧栏抽屉化（内联实例 `hidden md:flex`，无限滚动 observer 下沉单实例；Radix SheetTrigger 必须在 Sheet 树内——受控模式直接 onClick，渲染期上下文校验 tsc 查不出）。

**修复轮要点**（二轮评审交叉核实，报告 v2 有全部机理与测试映射）：运行中网关微信/企微扫码确认绑定死锁（六环节链）、spawn_status 跨会话泄露、deltachat 泄漏进程+双监护、任务表无界增长（50 条封顶淘汰）、DialogTrigger 渲染即炸、glob 绝对路径重定位、grep 大文件内存、drafts 跨 workspace、rename 幽灵 ID、matrix 退避重置、telegram import 排序等微瑕；共 14 个回归测试钉住。

上游同步注意：`pkg/tools/fs/glob_tool.go`/`grep_tool.go`（新文件）、`pkg/commands/cmd_drafts.go`+`evolution/runtime.go` 的 CandidateDraftsForReview/DraftByID/DecideDraft（WorkspaceID 过滤语义）、`tools/subagent.go` 的 RegisterTask 五参与 CompleteTask 淘汰、`deltachat/rpc.go` 的 killCurrent/generation、`web/backend/api/weixin.go+wecom.go` 的 `*BindingLocked` 拆分与 `restartGatewayAfterBinding` 锁外重启、`config/diagnostics.go` 的 toleratedLegacyNoopKeys、`memory/jsonl.go` 导出的 SessionExists——均为 fork 行为，同步时保留。

## 27. Trae 借鉴：seq 补发 + 入站幂等 + 工作区快照（2026-11-07/08）

来源：trae borrowing 增量清单（LIMULUS_MORE.md，第二轮目录级证据）。三项互相独立：

- **§一 出站 seq + 断线补发**（`89e563aa`）：`pkg/channels/pico/seq.go`——session 广播帧单调 seq + 512 环缓冲，重连 `?last_seq=N` 精确重放，缺口如实报 `stream.catchup{complete:false}`；连续同 message_id 的 update 合并入环。
- **§2.2 入站幂等**（`164ce3f7`）：`idempotency.go`——复用帧 ID 作幂等键（客户端本就逐发 UUID，零 wire 变更）；重复 `(sessionID, ID)` 回 `message.ack`（seq-less）不再起第二个 turn；投递失败回滚窗口记录；窗口 512/会话、LRU 256 会话，重启清空为文档化降级。
- **§2.1 工作区快照 + turn 级撤销**（`5d643213`→`d2b56edc` 四提交）：`pkg/snapshot`（manifest 权威、pre-image 内容寻址、最新版本软保护的预算淘汰、孤儿清扫）+ `checkpoint_hook.go`（BeforeTool 精确捕获 fs 写类工具 + exec 环绕 mtime 扫描 TrackExec）+ `agent.turn.end` deferred 提交版本 + `/revert` 级联撤销（撤销即消费，重复执行继续回溯）+ pico `revert.status` 帧（session 级带 seq 入补发环）+ `agent.revert` runtime 事件 + launcher 两只读端点。**默认关**（`tools.checkpoint.enabled`，普通 bool——默认关无存量兼容问题，`*bool` nil=on 约定不适用）。掩码契约：diff/查询输出过 `MaskAPIKeys`，存储原文不掩码（字节级恢复的前提）。
- busy 拦截序：`/revert` 在消息泵 busy 分支于 stop/compact/ask 之后拦截——恢复动作拒绝、只读 `list` 放行，绝不漏进 steering 队列。

上游同步注意：`pkg/channels/pico/seq.go`+`idempotency.go`+`revert_status` 帧+`message.ack` 帧、`pkg/snapshot/` 全包、`pkg/agent/checkpoint_hook.go`/`agent_revert.go`、`agent.go` busy 分支的 revert 拦截、`pkg/commands/cmd_revert.go`+`Runtime.RevertTurn`、`pkg/config` 的 `CheckpointConfig`、`web/backend/api/session_versions.go`、`wirePicoChannelCallbacks`（探针+通知器统一接线，setup/restartServices 双路）——均为 fork 行为，同步时保留；`TestCheckpointDisabledByDefault`/`TestRevertRestoresExactFileState`/`TestExecScanDetectsCreateModifyDelete` 等锚点必须全过。不要把「存储原文不掩码」按展示层掩码语义"修"齐（会破坏恢复保真），也不要把预算的"最新版本软保护"改成硬淘汰（撤销最近 turn 是主场景）。

## 28. 会话级模型切换（2026-11-18）

Web 聊天页的模型选择器**只对当前会话生效**，不修改配置文件——`config.json` 的默认模型原样保留。

**为什么不用现成的 `/switch`**：`/switch` 改的是 agent 的**全局**模型（`AgentInstance.Model`/Provider/Candidates/窗口），影响该 agent 服务的所有会话；且 `/switch` 在 turn 活跃时因 TryLock 失败直接返回 busy。会话级模型必须与二者都不同：粒度是**会话**，且不占用模型状态写锁。

**实现**（`pkg/agent/session_model.go` 新包级文件 + 若干接线）：

- **注册表**：`sessionModelRegistry`（`AgentLoop.sessionModels`）按会话键存 `SessionModel{ModelName, ContextWindow, DeclaredContextWindow}`。**纯内存**（与 `/switch` 同契约——重启回落配置默认，无需协调任何磁盘状态）。
- **解析（每回合）**：`resolveSessionModel` 在 `SetupTurn` **最开头**调用——因为后续每一步都读窗口（assemble 预算、主动压缩、trim-to-fit），必须先拿到会话窗口再算。解析出候选链（会话模型作主 + 配置 fallback 链作后备）、provider 实例、`min(per-model, agent base)` 窗口。
- **不改 agent 全局**：`AgentInstance.Model`/`Provider`/`Candidates`/`ContextWindow` **一个都不动**；覆盖只落在回合的 `turnExecution`（`activeCandidates`/`activeProvider`/`activeModelConfig`/`llmModelName`）与 `turnState.sessionModel` 上。**窗口读取全部改走 `ts.effectiveContextWindow()`**（`turn_state.go`）——assemble/压缩/裁剪/输出 clamp 六个读点统一收口。
- **窗口口径**：沿用 §24 的 min 语义（条目只能收紧 agent 上限，不能抬高）；`DeclaredContextWindow`（UI 展示）与 `ContextWindow`（门控）分离，同 §24。**会话模型覆盖轻量路由**（用户显式选的模型不该被 router 悄悄改道）。
- **端点**：`GET/POST /pico/session-model?session=<uuid>`（`pkg/channels/pico/pico_session_model.go`）——agent 侧经 `SessionModelController` 接口注入（`pkg/channels/pico` 不 import `pkg/agent`，避免包环），launcher 侧 `web/backend/api/pico.go` 走既有 pico 代理转发。返回模型名 + `context_window` + `compress_at`。
- **会话键映射**：`SessionKeyForChannelSession("pico", "pico:"+uuid)` 用**与入站泵完全相同**的路由机器推导不透明会话键（实测与 gateway 日志里的 `sk_v1_...` 逐一对上）。
- **前端**：`use-session-model.ts` hook（切会话时重载）+ `api/session-model.ts`；`ModelSelector` 新增 `sessionModel` prop（会话模型优先于配置默认）；聊天页的模型名与**输入框上下文环总量**跟随会话模型——环的 total 用会话模型窗口，**不用**上一模型的实时 usage total（否则切换后仍显示旧窗口）。

**锁纪律（关键）**：`runTurn` 全程持模型状态**读锁**。因此分两类 API：回合**内**用无锁的 `ts.effectiveContextWindow()`/`al.sessionBudgetWithOverride()`；回合**外**才用带锁的 `al.SessionContextUsage()`/`al.SessionCompactionBudget()`。**在回合内调用带锁版本会嵌套 RLock，与 `Close()` 的阻塞写锁互锁**——本特性第一版就踩了这个坑（`TestParallelMessageProcessing_DifferentSessionsProcessedConcurrently` 挂死 600s），现已按上述二分收口。

**并发语义（2026-11-18 评审 yellow 修复批，`76cb5f21`/`2e632192`）**：

- **busy 拒绝**：turn 活跃时 `SetSessionModel`（含清空）返回 `errSessionBusy`——回合持有会话解析出的 provider，换/清会把它从活回合脚下抽走（对有状态 provider 是致命的）。互斥锁 `sessionModelGate` 把 busy 检查与写注册表配成原子对，`registerActiveTurn` 持同一 gate 包裹注册——堵「check 过后 turn 才注册」的窗口。锁序 `modelMu→gate→registry.mu` 单向无环。
- **provider 原子解析**：`registry.ProviderFor(sessionKey, expectModel, create)` 把「查缓存→建 provider→存」收进注册表同一把锁；override 中途被换走返回哨兵 `errSessionModelOverrideChanged`，`resolveSessionModel` 乐观重试（≤3 次，耗尽则本回合走配置默认，下回合生效）。旧 `Provider`/`SetProvider` 两步法已删。
- **LRU 淘汰**：注册表上限 64 条（单调序号时钟），超限淘汰最旧并关其 provider；`inUse` 回调（指向 `activeTurnStates`）让淘汰跳过 turn 活跃的条目（长回合只在 resolve 时 touch，可能被推到淘汰序首）。跨进程删除（web 后端直删文件）无法挂钩，LRU 封顶兜底。
- **`/new` 清覆盖**：`rotateSession` 保留同一 sessionKey，不清则新会话静默跑在上一会话的模型上——现在**无条件**清除（`rotateSession` 持有消息自身的 pump placeholder 认领，「活跃则跳过」会恒跳过，评审实测击穿过一版）。
- **前端守卫**：POST 在途切会话不串显（`activeSessionIdRef` 三路径守卫）；断连清 `loadedSessionRef`，重连同会话重拉（网关重启清内存 override，旧值不再常驻选择器）。

上游同步注意：`pkg/agent/session_model.go`、`pkg/channels/pico/pico_session_model.go`、`pkg/gateway/pico_session_model.go`、`web/backend/api/pico.go` 的两条 session-model 路由、`web/frontend/src/api/session-model.ts` + `hooks/use-session-model.ts` 均为 fork 行为，同步时保留。锚点：`TestSetSessionModel_DoesNotMutateAgentModel`/`TestResolveSessionModel_WindowFollowsModel`/`TestSessionContextUsage_UsesSessionWindow`/`TestHandleSessionModel_*`/`TestResolveSessionModel_NoProviderLeakUnderSwitchStorm`/`TestRotateSession_ClearsSessionModelOverride`/`TestSetSessionModel_BusyDuringActiveTurn`。**不要**把会话模型改成写配置文件（那是 `/switch`/模型页的职责），**不要**在回合内调用带 RLock 的快照 helper，**不要**把 `ProviderFor` 拆回「查/建/存」三步（竞态窗口正是它堵住的）。

## 29. 大文件拆分（2026-11-25）

五个非测试大文件做**同包纯移动拆分**（零行为变化：不改签名、不重命名、不新增子包；拆分前后顶层声明集合经程序化比对守恒）。上游合并撞上这些文件时，以下表为准把上游改动映射到新位置：

| 原文件 | 行数 | 拆分后 |
|---|---|---|
| `pkg/config/config.go`（2559） | → 6 文件 | `config.go`（顶层骨架 334）/`config_agents.go`（533）/`config_channels.go`（271）/`config_models.go`（485，含 ModelConfig/ModelStreamingConfig/搜索 provider key）/`config_tools.go`（477，ToolsConfig 族+MCP）/`config_load.go`（489，LoadConfig/SaveConfig/ResetToDefaults/MakeBackup） |
| `pkg/tools/shell.go`（1911） | → 4 文件 | `shell.go`（执行入口 366）/`shell_run.go`（576，runSync/runBackground/execIOWaitDelay）/`shell_jobs.go`（400，list/poll/kill/sendKeys/PTY）/`shell_guard.go`（598，**defaultDenyPatterns**/guardCommand 族） |
| `pkg/channels/manager.go`（2308） | → 6 文件 | `manager.go`（生命周期+公共 API 812）/`manager_dispatch.go`（538，派发+重试）/`manager_streamer.go`（462，GetStreamer+streamer 装配）/`manager_http.go`（107）/`manager_feedback.go`（352，tool feedback+typing）/`manager_payload.go`（121，outboundMessage* 纯函数族） |
| `pkg/tools/integration/web.go`（2324） | → 7 文件 | `web.go`（装配 631）/`web_fetch.go`（349）/`search_providers.go`（247，Brave+Tavily）/`search_kagi.go`（277）/`search_cjk.go`（334，Sogou/Gemini/Baidu）/`search_rest.go`（415，DDG/Perplexity/SearXNG/GLM）/`search_ranges.go`（156，时间范围映射） |
| `pkg/channels/pico/pico.go`（2168） | → 6 文件 | `pico.go`（连接管理 312）/`pico_send.go`（507，发送+tool feedback 跟踪）/`pico_streamer.go`（239，流式语义——fork 红线）/`pico_ws.go`（646，WS+catchup+媒体下载路由）/`pico_a2ui.go`（167）/`pico_message.go`（355，判定+payload/媒体 helper） |

计划与执行记录：`docs/design/large-file-split-plan.zh.md`。同步规则：上游对上述五文件的 diff，按符号归属映射到新文件后再解冲突；`defaultDenyPatterns`（shell_guard.go）与 `ModelStreamingConfig`/`LoopDetectionConfig`/`ProtectSystemPaths` 的 `*bool` 语义（config_models.go/config_agents.go/config_tools.go）注释与代码一起搬运，不要拆散。

## 30. A2A v1.0 端点（2026-11-27，`3a6966d9..7f6a8fc9` 18 提交）+ agent-card 文件化（2026-11-28）

gateway 可选暴露标准 A2A v1.0 JSON-RPC 端点（agent card 发现 + message/send 同步 + message/stream SSE + tasks/get/tasks/cancel），供 GroupBridge 等外部 agent 免适配派活。**默认关**（`gateway.a2a.enabled`，普通 bool——新配置项默认关无存量兼容问题）；关闭时零 handler 注册（`TestGatewayA2ADefaultsOff` 钉死），`/health` `/ready` /pico 通道字节级不变。实现 `pkg/a2a/`（JSON-RPC 2.0 手搓零新依赖），设计 `docs/design/a2a/2026-11-27-a2a-server-plan.md`。

- **接线**：AskFunc → `ProcessDirectWithChannel(ctx, prompt, "a2a-"+contextId, "a2a", contextId)`——会话键 `a2a-<contextId>` 复用既有 session 持久化，不新建会话机制；两个 handler 挂共享 mux（`/.well-known/agent-card.json` 精确路径 + `"/"` 兜底，dynamicServeMux 最长前缀语义不遮蔽既有端点）。
- **bus delegate 链**：A2A 启用时 `SetStreamDelegate(ChainedStreamDelegate{Primary: a2a registry, Fallback: manager})`——a2a 渠道快照进 SSE，其余渠道走 manager 原路。
- **agent-card 文件化**（2026-11-28）：card 身份不在源码硬编码——`agent-card.json`（config.json 同目录，`CardFileName`）。首次启用时缺失则从 workspace 人格派生生成一次（`AGENT.md` frontmatter name/description → `SOUL.md` 首个非标题行 → 通用兜底；**长期记忆 MEMORY.md 刻意不参与**——card 是无鉴权发现文档，记忆非公开内容），之后文件为准、mtime 热重载、永不自动重生成；`url` 字段可覆盖公告地址（修 listenAddr 拼接对 NAT/代理部署不可拨号的问题）。协议层字段（protocolVersion/capabilities/securitySchemes/默认 modes）保持代码派生，文件写错不破坏 wire 契约。实现 `pkg/a2a/card_file.go`（`CardSpec`/`EnsureCardFile`/`ReloadableCard`）。

上游同步注意：`pkg/a2a/` 全包（card_file.go 为 fork 增量）、`pkg/gateway/gateway.go` 的 A2A 注册块 + `setupAndStartServices` 的 configPath 参数、`pkg/bus/bus.go` 的 streamMu（atomic.Value → RWMutex，因 delegate 可运行期替换类型，atomic.Value 换具体类型会 panic）、`pkg/channels/manager_http.go` 的 `RegisterHandler`、`pkg/channels/interfaces.go` 的 `TurnEndCapable`、`pkg/agent/agent.go` 的 `InvokeTurnEnd` defer、`pkg/agent/pipeline_streaming.go` 的 a2a 渠道流式硬编码（enabled/Throttle 1s/MinGrowth 1）、`pkg/config/gateway.go` 的 `GatewayA2AConfig`——均为 fork 行为，同步时保留。**不要修**：tasks/get 对未知 id 回 `-32002`（=TaskNotCancelable 码复用，bridge watcher 按文本匹配 -32002，"修正"为规范的 -32001 会掐断桥）；终态帧的 `"state":"completed"` 字符串匹配（JSON 转义保证答案文本不可能伪造该序列）。锚点测试：`TestGatewayA2ADefaultsOff`/`TestAuthRequired`/`TestMessageStreamE2E`/`TestTasksCancelLifecycle`/`TestEnsureCardFileGeneratesOnce`/`TestReloadableCardHotReload`。

**message/stream 生命周期（2026-11-28 评审修复批，与 card 文件化同批）**：harvester goroutine 是 ask 结果的**唯一**收割者（tracker Complete/Fail、幂等 settle、gate 释放、runCancels 回收）——SSE handler 断连/写失败早退不影响分离投递（客户端走掉后 tasks/get 仍拿到答案）。同批：①gate 持有期从 handler 改为 **turn 生命周期**（断连后分离 turn 未完时，同 context 新流排队而非并发第二 turn）；②`message/stream` 接入 messageId 幂等（`beginSingleFlightCtx` ctx 有界等待；leader 跑 turn、follower 等待后回放终态；成功答案入缓存 24h，失败不缓存重试重跑——与 message/send 同契约）；③`UnregisterIf`（晚返回的 handler 只删自己的注册，防误删后继 stream）；④`ChainedStreamDelegate` 补 `NotifySteering` 转发（bus 对顶层 delegate 断言，链不转发 = A2A 启用时全渠道 steering 确认静默失效）；⑤终态帧匹配补 `"state":"failed"`（harvester 现在也可能在 handler 存活时推 failed 帧）。锚点：`TestMessageStreamDetachedDelivery`/`TestMessageStreamIdempotentRetry`/`TestMessageStreamGateHeldUntilTurnEnd`/`TestChainedStreamDelegateNotifySteering`。**不要**把收割逻辑挪回 handler select 循环（那就是 P1 复发），**不要**把 gate 释放改回 handler return（并发第二 turn 复发），同 messageId 的双流测试期望是"第二条回放"而非"两条都跑"。

## 31. 项目全面更名 picoclaw → limulus（2026-12-03）

上游 sipeed/picoclaw 完全停止维护，fork 转正为唯一开发主线，用户决定做**彻底更名**（取代 §22 当年「仅品牌层」的范围决策）。改名原则：项目自称一律 limulus；指向上游仓库的事实性引用（fork 声明、上游 issue 链接、LICENSE 版权行）保留 `sipeed/picoclaw` 原名。

- **代码身份**：go module `github.com/sipeed/picoclaw` → `github.com/dddpeter/limulus`（import 1649 处）；`cmd/picoclaw` → `cmd/limulus`；CLI banner 重绘为 ANSI Shadow "LIMULUS"（LIMU 蓝 + LUS 红，同原 PICO/CLAW 双色结构）；`pkg/env.go` 的 `DefaultPicoClawHome`→`DefaultLimulusHome`（值 `.limulus`）；自动更新器生产 owner `sipeed`→`dddpeter`（updater.go）。
- **env 键**：`PICOCLAW_HOME/CONFIG/BUILTIN_SKILLS/BINARY/GATEWAY_HOST/KEY_PASSPHRASE/SSH_KEY_PATH/CHANNELS_*` 全部换 `LIMULUS_` 前缀（envkeys.go + credential.go + struct tag env:"…"）。**硬切**：unit/crontab/脚本里的旧键名不会兜底，漏改即静默回退默认值。
- **配置目录**：`~/.picoclaw` → `~/.limulus`（部署机一次性 `mv`，launcher-auth.db/launcher-config.json/config.json/workspace 随目录整体迁移；config.json 内的绝对路径同步改写）。
- **刻意不改**：① 渠道类型键 `"pico"` 与 web↔gateway 的 Pico Protocol、`pkg/channels/pico` 包名（存量配置在用、wire 协议名，go 内 1000+ 处，改了收益为零）；② LICENSE 上游版权行 "PicoClaw contributors"；③ fork-overview/CHANGELOG 中指向上游的历史叙述。
- **部署链路**：二进制 `/usr/bin/limulus` + `/usr/bin/limulus-launcher`，unit `limulus-launcher.service`，crontab 日志轮转路径同步。旧 `~/.local/bin/picoclaw-nr-gateway` 已是死链路，直接移除。
- 文档层：README/CHANGELOG/ROADMAP/CONTRIBUTING 及 219 个文档文件的本项目自称全部改名；上游事实引用（ROADMAP 的 `sipeed/picoclaw/issues/*` 链接、README fork 声明）保留原名。
