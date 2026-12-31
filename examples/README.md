# SDK 使用示例

- 发送：文本、文件（含图片）、图文混发、可交互消息、频道帖子
- 接收消息（事件）

## 运行准备

配置环境变量 `TUITUI_BOT_APPID` 和 `TUITUI_BOT_SECRET`，也支持 `.env` 方式，参考 [`.env.example`](.env.example) 文件。

## 发送 IM 消息

账号、UID 和群 ID 三种目标必须且只能指定一种：

```
go run ./examples/send-text --account alice
go run ./examples/send-text --uid 123456
go run ./examples/send-text --group 987654

go run ./examples/send-file --account alice
go run ./examples/send-mixed --account alice
go run ./examples/send-interactive --account alice
```

## 发送频道帖子

```
go run ./examples/send-post --team 123456 --channel 789012
```

## 上传并查询文件

上传示例文件，并输出文件 ID 和临时下载 URL：

```
go run ./examples/file-op
```

## 接收事件

```
go run ./examples/receive
```

连接成功后持续输出事件，按 `Ctrl+C` 退出。

## Agent 执行中间步骤上报

```
go run ./examples/agent-report

# 子 Agent 上报示例
go run ./examples/agent-report --subagent
```

## MCP Apps 审批机器人

调用 `client.MCPApps.ReplyCard` 时，单聊传 `MCPAppPost{Account: account, MessageID: msgID}`，群聊传 `MCPAppPost{GroupID: groupID, MessageID: msgID}`。消息 ID 取回调的 `data.msgid`，单聊用完整 `user_account`，群聊用 `data.group_id`。工具回调带 `context.message_id`，操作人仍取 `actor.account`。个人选择和下方审批示例仅适用于频道。

在 Go 模块目录运行。先配置机器人凭证和审批人的完整推推账号 `MCP_APP_APPROVER`。
测试环境可通过 `TUITUI_BOT_API_BASE_URL` 和 `TUITUI_BOT_WEBSOCKET_BASE_URL` 指定入口。
示例启动时会上传静态 HTML，收到直接 @ 后会向真实帖子发卡，请使用专用测试频道。

```
go run ./examples/mcp-apps
go run ./examples/mcp-apps --http
```

第一条使用 WS。第二条在 `127.0.0.1:8080/callback` 接收 HTTP POST，需要将已登记的回调地址
转发到此处，保留原始正文和机器人校验头。两个入口可以分别测试，也可以在同一目录同时启动。

1. 在频道直接 @ 机器人。示例调用 `Client.MCPApps.ClaimContext` 领取本轮新帖的选择。
   有选择时核对 `actor.account` 与 `user_account`，记录后调用 `AcceptSelections`，再用 `ReplyCard` 发布共享内容。
   纯展示卡可直接传入 `MCPAppPost` 和 `ReplyMCPAppCardOptions`，省略工具和选择能力。
2. 换有读帖权限的账号查询、提交审批。示例通过 `ValidateToolCall` 校验 `mcp_app_tool_call`，
   仅允许指定审批人提交。保持域名后缀和数字账号的前导零。工具参数不决定操作者。
3. `CompleteTool` 将处理结果或拒绝单独发回操作页面。首次审批通过后，示例另用 `UpdateCard`
   更新共享快照。选择方案后，在同一主帖再次直接 @ 机器人，可验证个人选择交付。

以上网络方法返回响应中的 `datas`。卡片的 `version` 是 JSON 数字，选择的 `version` 是字符串。
示例用 `.mcp-apps-sample/` 在同一台机器上按应用和请求 ID 原子去重。处理中收到重复投递会跳过，
审批记录写入后才保存成功回执，已完成请求只重发原回执。
该目录包含个人选择和审批记录，测试后请清理。生产应用应在业务存储中跨实例去重并持久化回执，
避免将个人选择、工具参数和私有结果写入共享卡片或日志。

## 搜索用户

```
go run ./examples/user-search 张三
```

仅需机器人凭证，输出命中的用户数组，不建立事件订阅。

## 直接发送文件 URL

以下示例使用已创建的客户端；请替换为可下载的真实文件 URL。

```go
response, err := client.IM.SendFileByURL(ctx, tuitui.SendIMFileByURLOptions{
    To: client.To.Account("alice"),
    URL: "https://example.com/report.pdf",
    Filename: "季度报告.pdf",
})
```

文件名可省略，默认由服务端取 URL 路径中的文件名。此入口直接发送 IM 文件消息，SDK 不下载、上传或自动识别图片；内网 URL 受服务端 SSRF 策略限制。原有文件发送方法保留下载、识别并上传来源的行为。
