# QQ 机器人远程对话

通过 QQ 官方机器人的单聊，把普通文本发送给 Kero 中已经运行的 Agent。绑定持续生效，直到显式切换、解除绑定或目标失效；桌面上的会话焦点不会改变 QQ 绑定。

## 前提

- 运行包含本功能的 Kero 和 `kerod`；使用 CLI 时需要对应版本的 `kero`。旧版 daemon 不支持 `agent.input`／`agent.read`，会拒绝操作，不会降级成无校验的终端输入。
- 扫码授权机器人，或在 QQ 开放平台创建机器人并取得 `AppID` 和 `AppSecret`。手工配置时，开发基础设置选择 **WebSocket**，为测试账号开放单聊使用范围。无需公网回调服务。
- 在 Kero 中打开目标项目，启动 Claude Code、Codex、Antigravity（`agy`）等 Agent，并确认 hooks 已上报 Agent 对话 ID。Codex 如提示钩子审批，先用 `/hooks` 批准 Kero hooks。参见 [Agent 文档](agents.md) 。
- 当前发送保护需要 POSIX 前台进程探测，先用于 macOS／Linux；Windows 前台识别及真实设备联调尚未验收，不承诺 Windows 可用。

## 在设置中接入

进入 **设置 → 渠道 → QQ 机器人**。

1. 选择「扫码绑定」，点击「显示二维码」，使用手机 QQ 扫描并确认授权。二维码过期后自动刷新，可取消或切换到手工配置。扫码协议对照腾讯官方 `@tencent-connect/qqbot-connector` 1.2.0 实现，不需要 Node.js。
2. 如果已有机器人，选择「手工配置」，填写 `AppID` 和 `AppSecret`，点击「测试并保存」。留空 AppSecret 可沿用同一机器人的已保存密钥。测试验证访问凭证及网关发现，在线状态以实际 WebSocket READY 为准。
3. 在「允许访问的项目」中勾选一个或多个项目；修改授权范围前先停用渠道，重新启用时保存并应用。扫码接口返回的 `user_openid` 会作为授权用户；手工配置可以填写已知 OpenID，或留空并在启用后用本机显示的 `/pair <配对码>` 完成授权。扫码成功和凭据保存本身不会启用项目访问。
4. 点击「启用渠道」。在线后，在设置中的「会话绑定」选择 Agent 窗格并绑定，也可在 QQ 使用 `/sessions` 和 `/bind <ID>`。

渠道显示连接中、在线、重连中、断开中和连接失败等状态。启用后会在本机 `kerod` 就绪时自动恢复连接，关闭设置窗口不影响运行；退出应用或停用渠道会停止桥接，本地 Agent 任务继续执行。当前不跨应用重启恢复 Agent 会话绑定，需要重新选择目标。

手工配对成功后可点击「记住已配对用户」，后续连接沿用该身份。「重新配对」会停止旧桥接、清除记录的授权用户并生成新的配对码，需要重新绑定会话；不会终止本地 Agent 任务，但旧桥接中的待回传结果不再自动跟踪。

AppSecret 只存入 MyGo 的系统凭据库：macOS Keychain、Windows Credential Manager 或 Linux Secret Service。`qq-channel.json` 只存 AppID、凭据引用、授权项目列表、默认项目、授权用户和启用状态。凭据库不可用或保存失败时会报错，**不会回退到明文文件**。配置更换成功后会移除旧的凭据项；自动化验证使用模拟凭据库，不修改本机真实 Keychain。

GUI 和 CLI 不要同时连接同一个机器人，避免重复登录和消息投递。

## 通过 CLI 启动

在本机终端中设置环境变量。AppSecret 通过静默读取输入，避免把真实密钥写入命令历史或仓库；以下 `read -s` 适用于 Bash／Zsh。

```sh
export KERO_QQ_APP_ID='你的 AppID'
read -s KERO_QQ_APP_SECRET
export KERO_QQ_APP_SECRET
kero projects --json
kero qq --project <完整项目ID或唯一项目名称>
```

输入 `read -s KERO_QQ_APP_SECRET` 后，粘贴 AppSecret 并按回车，再执行后续命令。不要把实际密钥发给机器人。

桥接会在本机显示一次性配对码，有效期为十分钟。在 QQ 私聊机器人发送 `/pair <配对码>`，配对后只接受该 QQ 身份的单聊消息。其他用户和所有群消息不能读取或操作项目。配对码应只在本机查看，不要分享或将标准输出存入公共日志。

如果已经知道自己的 QQ `user_openid`，可先设置 `KERO_QQ_USER_OPENID`，启动时直接限定该用户，跳过配对。这个值是机器人收到的单聊身份标识，**不是 QQ 号码**。

保持 `kero qq` 进程运行。Ctrl+C 只停止桥接，不关闭 Kero 会话或中断 Agent。配对身份、绑定、去重记录及待回传任务仅存内存；QQ 网络重连保留这些状态，桥接退出或 daemon 断连后重新启动需要重新绑定。一个机器人只运行一个桥接实例，避免重复登录与重复投递。

## QQ 中的操作

| 指令 | 行为 |
| --- | --- |
| `/projects` | 列出已授权且仍存在的本机项目，标记当前项目 |
| `/project <ID或名称>` | 切换当前项目并解除原绑定；名称重名时需完整 ID，选择当前项目保留绑定 |
| `/sessions` | 列出当前项目的会话，每个会话紧凑显示一行（含序号、会话 ID、简短标题、Agent／shell 与状态；多窗格内联列出窗格 ID） |
| `/bind <ID>`／`/use <ID>` | 绑定完整会话 ID 或窗格 ID；有多个 Agent 时必须指定窗格 |
| `/status` | 查看当前项目、绑定及状态；未绑定时也显示项目 |
| `/read` | 读取绑定窗格最近 80 行，长内容只返回末尾 |
| `/interrupt` | 校验绑定后发送 Ctrl+C，不代表强制结束进程 |
| `/unbind` | 解除绑定；已发送的任务继续执行并回传原会话结果 |
| `/help` | 查看指令 |

```text
/projects
/project <项目A的ID>
/sessions
/bind <会话A的ID>
帮我检查当前项目的测试
继续处理失败项
/project <项目B的ID>
/sessions
/bind <会话B的ID>
介绍一下项目结构
```

绑定后普通消息直接发送，无需 `/send`。切换绑定不会迁移 Agent 上下文：A、B 保持各自对话。A 的待完成任务不会被切换中断，结果回传仍带 A 的来源标签。

项目切换只在已授权范围内生效，独立于桌面焦点；切换后需重新 `/bind`，原项目已发送的任务继续执行，结果保留原项目和会话来源。当前项目选择仅在桥接运行期间保留，重启渠道回到保存的默认项目并清除绑定。旧单项目配置只迁移为该项目的授权列表，不自动开放其他项目；CLI 的 `--project` 仍仅授权指定的单个项目。

以 `/` 开头的文本优先作为桥接指令处理；要发送 Agent 自身的指令，在前面多加一个 `/`，例如 `//compact` 会向 Agent 发送 `/compact`。这类指令可能重置对话；对话 ID 变化后需要重新绑定。

## 发送和回传规则

- 绑定锁定项目、会话、窗格、工作目录、Agent 类型和对话 ID。没有可靠对话 ID 时拒绝绑定；发现目标变化时停止转发，要求重新绑定。
- daemon 在输入前再次校验身份，并即时检查前台进程，防止使用过期的 Agent 状态向 shell 发送文本。这仍是 PTY 交互：本机操作与进程退出不能与远端输入做到操作系统级原子化；请避免在同一窗格同时操作。
- Agent 忙碌、处于等待审批／问答状态，或该窗格仍有 QQ 任务待回传时，普通消息不进入终端，也不排队。权限审批先在本机处理；需要中断时使用 `/interrupt`。
- 仅接收纯文本（入站 `\r\n`／`\r` 自动归一化为 `\n`）。图片、文件、语音、引用消息和终端控制字符不会转发。文本上限为 16 KiB，以 bracketed paste 加 Enter 投递；不同 Agent 对粘贴提交的实际响应仍需真人联调。
- 发送前记录结构化会话记录边界，输入确认送达后回复一次确认；观察到执行／输出活动后，状态为空闲且稳定两秒（或持续空闲满四秒，避免 TUI 刷新饿死轮询），再读取当前轮次的最终回答。Codex 通过用户消息、`turn_id` 和完成事件关联（忽略系统注入包装块），Claude Code 通过用户消息、消息链和 `stop_reason`（含 `max_tokens`）关联，Antigravity 优先读取 `transcript_full.jsonl` 并通过 `USER_INPUT`（提取 `<USER_REQUEST>`）与无 `tool_calls` 的已完成 `PLANNER_RESPONSE` 关联；不回传历史、工具输出或中间进度。记录写入延迟时最多额外等待至空闲稳定十秒（持续空闲上限十五秒）；无法可靠关联、本机输入插入、记录缺失／截断、超出 8 MiB 读取范围或其他 Agent 格式未支持时，明确提示无法读取，不回退发送终端内容。`/read` 仍用于主动查看终端快照。暂不提供逐字流式回复，真实 Agent 联调仍需验收。
- 同一 QQ 消息按消息 ID 和可用的 `msg_idx` 去重，不因 QQ 重投、回复失败或网络重连而自动重发任务。超过五分钟的旧输入不会执行。去重记录保留 65 分钟，有界存储满时停止接受新输入，避免淘汰仍有效记录后重复执行。
- 每个任务使用原消息 ID 回复，确认使用 `msg_seq=1`，最终回答按单聊被动回复配额自动分段（最多 3 段，使用 `msg_seq=2..4`），超过 3 段时保留开头段落与末尾摘要并提示在本机查看全文。`/read` 维持单条末尾截断。第一版不发送无消息上下文的主动通知。等待超过 55 分钟时停止自动跟踪并提示 `/read`，不终止本地任务。
- 回答及手动读取的终端输出会通过 QQ 平台传输，请仅对自己授权远程查看的项目启用；不要在终端显示密钥。

## 验证范围

自动化覆盖本地模拟 QQ HTTP／WebSocket、扫码任务创建／过期刷新／取消、官方 connector 凭据互通、模拟系统凭据库的保存与回滚、设置页真实输入和输入连续性、鉴权、心跳、恢复连接、身份配对、消息去重、持续绑定、切换后的迟到回复、忙碌／失效拦截和真实 PTY 输入。深浅色截图已检查，截图中的测试二维码通过 macOS CoreImage 识别。真实 QQ 账号、实际 Agent TUI、真实系统凭据库授权、多端并发以及 Linux／Windows 实机仍需验收。

二维码编码使用 `rsc.io/qr v0.2.0`，这是现有标准库和 MyGo 未提供的能力。该库为纯 Go，无额外运行依赖；维护频率较低（主仓最近代码提交为 2022 年，仍有后续 issue 关闭记录），因此固定版本，并通过 PNG 解码、渲染截图和独立二维码识别验证当前使用范围。

协议参考，按当前官方文档核对，不沿用旧 SDK 中关于 WebSocket 下线的说明：

- [接入与 WebSocket 配置](https://bot.q.qq.com/wiki/) 。
- [访问凭证](https://bot.q.qq.com/wiki/develop/api-v2/dev-prepare/access-token.html) 。
- [WebSocket 协议](https://bot.q.qq.com/wiki/develop/api-v2/dev-prepare/event-emit/websocket.html) 。
- [单聊事件](https://bot.q.qq.com/wiki/develop/api-v2/autogen/event/c2c_message_create.html) 。
- [发送单聊消息](https://bot.q.qq.com/wiki/develop/api-v2/autogen/api/v2_users_user_openid_messages.post.html) 。
- [腾讯官方扫码接入参考](https://github.com/tencent-connect/openclaw-qqbot/blob/main/src/setup/login.ts) 与 [connector 包](https://www.npmjs.com/package/@tencent-connect/qqbot-connector) 。
