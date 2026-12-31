# 真实环境 E2E 测试

将仓库根目录 `.env.example` 复制为 `.env`，填写：

- `TUITUI_BOT_APPID`、`TUITUI_BOT_SECRET`
- `TUITUI_BOT2_APPID`、`TUITUI_BOT2_SECRET`
- `TARGET_ACCOUNT`、`TARGET_GROUP`
- `TARGET_TEAM`、`TARGET_CHANNEL`

也可以直接设置同名进程环境变量，已有环境变量优先于根 `.env`。运行：

```
go test -tags e2e ./tests/e2e
```

测试会发送真实消息、发布团队帖子、读取文件空间、创建并删除临时目录，并全量覆盖 Bot 1 的快捷
指令。快捷指令测试会设置并读取带 `golang` tag 的指令，用于明确标识该指令由 Go SDK 写入。
双 Bot 测试会为 Bot 1 建立 WebSocket；运行前应停止其他使用相同凭据接收事件的进程。

## MCP Apps 发卡与更新

```
go test -tags=e2e ./tests/e2e -run TestMCPApps -v
```

使用 Bot 1 凭证、`TARGET_TEAM` 和 `TARGET_CHANNEL`。请先用 `TUITUI_BOT_API_BASE_URL` 指向已开通
MCP Apps 的测试环境。用例会发真实帖子、上传 HTML、重复发卡验证幂等并更新共享快照。

## 用户搜索专测

```
go test -tags=e2e ./tests/e2e -run TestUser -v
```

只读搜索 `zhq` 并输出命中数量，仅需 Bot 1 凭证。
