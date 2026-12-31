package main

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	tuitui "github.com/tuitui-open/bot-sdk-golang"
)

func Test校验应用身份时间和原始回调(t *testing.T) {
	raw := []byte(`{"event":"mcp_app_tool_call"}`)
	headers := func(timestamp string) http.Header {
		h := http.Header{}
		h.Set("X-Tuitui-Robot-Appid", "123")
		h.Set("X-Tuitui-Robot-Timestamp", timestamp)
		h.Set("X-Tuitui-Robot-Nonce", "test")
		h.Set("X-Tuitui-Robot-Checksum", fmt.Sprintf("%x", sha1.Sum([]byte("example"+timestamp+"test"+string(raw)))))
		return h
	}
	valid := headers(strconv.FormatInt(time.Now().UnixNano()/1e6, 10))
	if !verifyWebhook("123", "example", valid, raw) ||
		verifyWebhook("456", "example", valid, raw) ||
		verifyWebhook("123", "example", headers("1"), raw) ||
		verifyWebhook("123", "example", valid, []byte("{}")) {
		t.Fatal("回调校验未按约定工作")
	}
}

func Test审批操作只信操作人账号且重复投递不重复更新(t *testing.T) {
	var effects []string
	var claims, confirmations, replies int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if strings.Contains(fmt.Sprint(payload), "个人选择") {
			t.Error("个人选择不得转发到卡片或回执")
		}
		switch r.URL.Path {
		case "/agent/mcp-app/context":
			claims++
			_, _ = w.Write([]byte(`{"errcode":0,"datas":{"delivery_id":"d","actor":{"account":"alice"},"deadline_ms":4102444800000,
				"selections":[{"card_id":"old","client_card_id":"approval-80","post_id":"80","version":"v2","content":[{"type":"text","text":"个人选择"}]}]}}`))
		case "/agent/mcp-app/reply":
			replies++
			if replies == 1 {
				w.WriteHeader(http.StatusGatewayTimeout)
				return
			}
			effects = append(effects, "发卡")
			_, _ = w.Write([]byte(`{"errcode":0,"datas":{"card_id":"c42","version":1}}`))
		case "/agent/mcp-app/complete":
			if payload["kind"] == "selection_accepted" {
				confirmations++
				if payload["delivery_id"] != "d" {
					t.Error("重投应确认原批次")
				}
				if confirmations == 1 {
					w.WriteHeader(http.StatusGatewayTimeout)
					return
				}
				effects = append(effects, "确认")
			} else if payload["error"] != nil {
				effects = append(effects, "拒绝")
			} else {
				effects = append(effects, "成功")
			}
			_, _ = w.Write([]byte(`{"errcode":0,"datas":{"accepted":true}}`))
		case "/agent/mcp-app/update":
			effects = append(effects, "更新")
			_, _ = w.Write([]byte(`{"errcode":0,"datas":{"card_id":"c42","version":2}}`))
		default:
			t.Error(r.URL.Path)
		}
	}))
	bot := tuitui.NewClient("app", "secret", &tuitui.ClientOptions{APIBaseURL: server.URL})
	defer server.Close()
	dir, err := ioutil.TempDir("", "approval-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	app := approval{api: bot.MCPApps, appID: "app", dir: dir, approver: "bob@example.test",
		resource: tuitui.MCPAppResource{ResourceID: "file", URI: "ui://approval/detail", SHA256: "digest"},
	}
	post := tuitui.EventBody{"event": tuitui.EventTeamsPostCreate, "user_account": "bob@example.test", "data": map[string]interface{}{
		"at_me": true, "team_id": "60", "channel_id": "70", "post_id": "81",
	}}
	if err := app.handle(context.Background(), post); err == nil || len(effects) != 0 {
		t.Fatal("账号不匹配时不得确认或发卡")
	}
	post["user_account"] = "alice"
	for i := 0; i < 4; i++ {
		err := app.handle(context.Background(), post)
		if (i < 2) != (err != nil) {
			t.Fatalf("第 %d 次收帖错误不符合预期 %v", i+1, err)
		}
	}
	if claims != 2 || confirmations != 2 || replies != 2 {
		t.Fatalf("含一次账号不匹配，领取 %d 次，确认 %d 次，发卡 %d 次", claims, confirmations, replies)
	}
	tool := tuitui.EventBody{
		"event": tuitui.EventMCPAppToolCall, "request_id": "r1", "deadline_ms": float64(4102444800000),
		"card_id": "c42", "client_card_id": "approval-81", "actor": map[string]interface{}{"account": "alice"},
		"context": map[string]interface{}{"team_id": "60", "channel_id": "70", "topic_post_id": "80", "post_id": "81"},
		"tool":    map[string]interface{}{"name": "approval.submit", "arguments": map[string]interface{}{"decision": "approve", "account": "bob@example.test"}},
	}
	if err := app.handle(context.Background(), tool); err != nil {
		t.Fatal(err)
	}
	tool["request_id"] = "r2"
	tool["actor"] = map[string]interface{}{"account": "bob@example.test"}
	// 审批记录路径被目录占用，首次办理及同一请求的重投都不能回传成功。
	approved := app.record("approved", "81")
	if err := os.Mkdir(approved, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := app.handle(context.Background(), tool); err == nil {
			t.Errorf("审批写入失败时第 %d 次投递未报错", i+1)
		}
	}
	if fmt.Sprint(effects) != "[确认 发卡 拒绝]" {
		t.Fatalf("审批未落盘却发送了回执或更新 %v", effects)
	}
	if _, err := os.Stat(app.record("tool", "r2")); !os.IsNotExist(err) {
		t.Fatal("审批失败后不应留下可重放的成功回执")
	}
	if err := os.Remove(approved); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := app.handle(context.Background(), tool); err != nil {
			t.Fatal(err)
		}
	}
	if fmt.Sprint(effects) != "[确认 发卡 拒绝 成功 更新 成功]" {
		t.Fatalf("操作顺序错误 %v", effects)
	}
}
