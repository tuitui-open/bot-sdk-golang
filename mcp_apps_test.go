package tuitui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const mcpTestDigest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

type mcpTestLog struct {
	Logger
	t *testing.T
}

func (l mcpTestLog) Debug(message string, args ...interface{}) {
	line := message + fmt.Sprint(args...)
	if strings.Contains(line, "等待审批") || strings.Contains(line, "方案二") {
		l.t.Error("日志包含卡片或个人选择内容")
	}
}

func mcpTestResult() MCPAppResult {
	return MCPAppResult{"content": []interface{}{map[string]interface{}{"type": "text", "text": "等待审批"}}}
}

func mcpTestRequest(t *testing.T, action, requestJSON, responseJSON string, send func(*MCPAppsAPI) (APIResponse, error)) (APIResponse, error) {
	t.Helper()
	var want map[string]interface{}
	if requestJSON != "" {
		if err := json.Unmarshal([]byte(requestJSON), &want); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/agent/mcp-app/"+action || r.Header.Get("Authorization") != "Bearer app-secret" {
			t.Errorf("请求路径或应用身份错误 %s %s", r.Method, r.URL.Path)
		}
		if want != nil {
			var got map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("请求错误 %v %+v", err, got)
			}
		}
		_, _ = w.Write([]byte(responseJSON))
	}))
	defer server.Close()
	return send(NewClient("app", "secret", &ClientOptions{APIBaseURL: server.URL, Logger: mcpTestLog{t: t}}).MCPApps)
}

func TestMCPApps发卡与更新只写共享字段(t *testing.T) {
	ctx := context.Background()
	post := MCPAppPost{TeamID: "60", ChannelID: "70", PostID: "81"}
	card := ReplyMCPAppCardOptions{
		ClientCardID: "approval-42", Title: "审批",
		Resource: MCPAppResource{ResourceID: "file", SHA256: mcpTestDigest, URI: "ui://approval/detail"},
		Result:   mcpTestResult(), ToolInput: map[string]interface{}{"item": 42},
		Tools: []MCPAppTool{
			{Name: "approval.status", Title: "查询", ReadOnly: true},
			{Name: "approval.submit", Title: "提交", ReadOnly: false},
		},
		AllowSelection: true, ActionsExpireAtMS: 1893456000000,
	}
	created, err := mcpTestRequest(t, "reply", `{
		"team_id":"60", "channel_id":"70", "post_id":"81", "client_card_id":"approval-42", "title":"审批",
		"resource":{"resourceId":"file","sha256":"`+mcpTestDigest+`","uri":"ui://approval/detail"},
		"result":{"content":[{"type":"text","text":"等待审批"}]}, "tool_input":{"item":42},
		"tools":[{"name":"approval.status","title":"查询","readOnly":true},{"name":"approval.submit","title":"提交","readOnly":false}],
		"allow_selection":true, "actions_expire_at_ms":1893456000000
	}`, `{"errcode":0,"datas":{"card_id":"c42","version":1,"future":true}}`, func(api *MCPAppsAPI) (APIResponse, error) {
		return api.ReplyCard(ctx, post, card)
	})
	if err != nil || created["card_id"] != "c42" || created["version"] != float64(1) || created["future"] != true {
		t.Fatalf("发卡结果有误 %v %v", created, err)
	}
	updated, err := mcpTestRequest(t, "update", `{
		"card_id":"c42","expected_version":1,"title":"审批","result":{"content":[],"structuredContent":{"approved":true}}
	}`, `{"errcode":0,"datas":{"card_id":"c42","version":2}}`, func(api *MCPAppsAPI) (APIResponse, error) {
		return api.UpdateCard(ctx, UpdateMCPAppCardOptions{
			CardID: "c42", ExpectedVersion: 1, Title: "审批",
			Result: MCPAppResult{"content": []interface{}{}, "structuredContent": map[string]interface{}{"approved": true}},
		})
	})
	if err != nil || updated["version"] != float64(2) {
		t.Fatalf("更新结果有误 %v %v", updated, err)
	}
}

func TestMCPApps展示卡可带模板元数据(t *testing.T) {
	_, err := mcpTestRequest(t, "reply", `{
		"team_id":"60","channel_id":"70","post_id":"81","client_card_id":"42","title":"审批",
		"resource":{"resourceId":"file","sha256":"`+mcpTestDigest+`","uri":"ui://approval/detail","_meta":{"display":"inline"}},
		"result":{"content":[{"type":"text","text":"等待审批"}]}
	}`, `{"errcode":0,"datas":{"card_id":"c42","version":1}}`, func(api *MCPAppsAPI) (APIResponse, error) {
		post := MCPAppPost{TeamID: "60", ChannelID: "70", PostID: "81"}
		return api.ReplyCard(context.Background(), post, ReplyMCPAppCardOptions{
			ClientCardID: "42", Title: "审批", Result: mcpTestResult(),
			Resource: MCPAppResource{
				ResourceID: "file", SHA256: mcpTestDigest, URI: "ui://approval/detail",
				Meta: map[string]interface{}{"display": "inline"},
			},
		})
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMCPApps按新帖领取个人选择并显式确认(t *testing.T) {
	ctx := context.Background()
	claim := func(api *MCPAppsAPI) (APIResponse, error) {
		return api.ClaimContext(ctx, MCPAppPost{TeamID: "60", ChannelID: "70", PostID: "82"})
	}
	request := `{"team_id":"60","channel_id":"70","post_id":"82"}`
	for _, account := range []string{"bob@example.test", "00123"} {
		batch, err := mcpTestRequest(t, "context", request, `{"errcode":0,"datas":{
			"delivery_id":"d","actor":{"account":"`+account+`"},"deadline_ms":1893456000000,
			"selections":[{"card_id":"c42","client_card_id":"approval-42","post_id":"81","version":"v2","content":[{"type":"text","text":"方案二"}],"future":1}]
		}}`, claim)
		if err != nil || batch["delivery_id"] != "d" || batch["actor"].(map[string]interface{})["account"] != account {
			t.Fatalf("批次身份有误 %v %v", batch, err)
		}
		selection := batch["selections"].([]interface{})[0].(map[string]interface{})
		if selection["version"] != "v2" || selection["future"] != float64(1) {
			t.Fatal("未保留选择字段")
		}
	}
	empty, err := mcpTestRequest(t, "context", request, `{"errcode":0,"datas":{"selections":[]}}`, claim)
	if err != nil || len(empty["selections"].([]interface{})) != 0 || empty["delivery_id"] != nil {
		t.Fatalf("空批次有误 %v %v", empty, err)
	}
	accepted, err := mcpTestRequest(t, "complete", `{"kind":"selection_accepted","delivery_id":"d"}`,
		`{"errcode":0,"datas":{"accepted":true}}`, func(api *MCPAppsAPI) (APIResponse, error) {
			return api.AcceptSelections(ctx, "d")
		})
	if err != nil || accepted["accepted"] != true {
		t.Fatalf("确认失败 %v %v", accepted, err)
	}
}

func TestMCPApps工具回执区分业务结果和拒绝(t *testing.T) {
	for _, tc := range []struct {
		outcome MCPAppToolOutcome
		payload string
	}{
		{MCPAppToolOutcome{Result: mcpTestResult()}, `"result":{"content":[{"type":"text","text":"等待审批"}]}`},
		{MCPAppToolOutcome{Result: MCPAppResult{"content": []interface{}{}, "isError": true}}, `"result":{"content":[],"isError":true}`},
		{MCPAppToolOutcome{Error: &MCPAppError{Code: "denied", Message: "拒绝"}}, `"error":{"code":"denied","message":"拒绝"}`},
	} {
		accepted, err := mcpTestRequest(t, "complete", `{"kind":"tool_result","request_id":"r",`+tc.payload+`}`,
			`{"errcode":0,"datas":{"accepted":true}}`, func(api *MCPAppsAPI) (APIResponse, error) {
				return api.CompleteTool(context.Background(), "r", tc.outcome)
			})
		if err != nil || accepted["accepted"] != true {
			t.Fatalf("工具回执失败 %v %v", accepted, err)
		}
	}
}

func TestMCPApps拒绝冲突回执和无效响应(t *testing.T) {
	ctx := context.Background()
	api := &MCPAppsAPI{}
	if _, err := api.UpdateCard(ctx, UpdateMCPAppCardOptions{CardID: "c", Title: "审批", Result: mcpTestResult()}); err == nil || !strings.Contains(err.Error(), "expected_version") {
		t.Fatal("未拒绝无效版本")
	}
	for _, outcome := range []MCPAppToolOutcome{{}, {Result: mcpTestResult(), Error: &MCPAppError{Code: "denied", Message: "拒绝"}}} {
		if _, err := api.CompleteTool(ctx, "r", outcome); err == nil {
			t.Fatal("result 与 error 必须二选一")
		}
	}
	for _, raw := range []string{`{"errcode":0}`, `{"errcode":0,"datas":{"accepted":false}}`, `{"errcode":0,"datas":{"accepted":"true"}}`} {
		if _, err := mcpTestRequest(t, "complete", "", raw, func(api *MCPAppsAPI) (APIResponse, error) {
			return api.AcceptSelections(ctx, "d")
		}); err == nil {
			t.Fatalf("接受了无效响应 %s", raw)
		}
	}
	for _, raw := range []string{
		`{"errcode":0,"datas":{"selections":null}}`,
		`{"errcode":0,"datas":{"selections":[{}],"delivery_id":"d","actor":{"uid":"a"}}}`,
		`{"errcode":0,"datas":{"selections":[{"card_id":"c","client_card_id":"1","post_id":"81","version":2,"content":[]}],"delivery_id":"d","actor":{"account":"00123"},"deadline_ms":4102444800000}}`,
	} {
		if _, err := mcpTestRequest(t, "context", "", raw, func(api *MCPAppsAPI) (APIResponse, error) {
			return api.ClaimContext(ctx, MCPAppPost{TeamID: "60", ChannelID: "70", PostID: "82"})
		}); err == nil {
			t.Fatalf("接受了无效批次 %s", raw)
		}
	}
	for _, raw := range []string{`{"errcode":0,"datas":{"card_id":"c42","version":"1"}}`, `{"errcode":0,"datas":{"version":2}}`} {
		if _, err := mcpTestRequest(t, "update", "", raw, func(api *MCPAppsAPI) (APIResponse, error) {
			return api.UpdateCard(ctx, UpdateMCPAppCardOptions{CardID: "c42", ExpectedVersion: 1, Title: "审批", Result: mcpTestResult()})
		}); err == nil {
			t.Fatalf("接受了无效卡片 %s", raw)
		}
	}
	_, err := mcpTestRequest(t, "complete", "", `{"errcode":42,"errmsg":"expired"}`, func(api *MCPAppsAPI) (APIResponse, error) {
		return api.AcceptSelections(ctx, "d")
	})
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatal("没有保留服务端错误")
	}
}

func TestMCPApps工具事件校验保留原操作人和未知字段(t *testing.T) {
	const raw = `{
		"event":"mcp_app_tool_call","request_id":"r","deadline_ms":4102444800000,
		"card_id":"c42","client_card_id":"approval-42","actor":{"account":"bob@example.test"},
		"context":{"team_id":"60","channel_id":"70","topic_post_id":"80","post_id":"81"},
		"tool":{"name":"approval.submit","arguments":{"decision":"approve","account":"other"}},"future":true
	}`
	var body EventBody
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatal(err)
	}
	api := NewClient("app", "secret", nil).MCPApps
	if EventMCPAppToolCall != body["event"] {
		t.Fatal("事件名错误")
	}
	original, _ := json.Marshal(body)
	if err := api.ValidateToolCall(body); err != nil {
		t.Fatal(err)
	}
	after, _ := json.Marshal(body)
	if string(original) != string(after) {
		t.Fatal("校验修改了原始事件")
	}
	for _, actor := range []map[string]interface{}{{"uid": "123"}, {"account": 123}, {"account": ""}} {
		body["actor"] = actor
		if err := api.ValidateToolCall(body); err == nil {
			t.Fatal("不得代填操作人")
		}
	}
	body["actor"] = map[string]interface{}{"account": "00123"}
	if err := api.ValidateToolCall(body); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"account", "group_id"} {
		target := map[string]interface{}{key: "51", "message_id": "81"}
		body["context"] = target
		if err := api.ValidateToolCall(body); err != nil {
			t.Fatal(err)
		}
		target["post_id"] = "81"
		if err := api.ValidateToolCall(body); err == nil {
			t.Fatal("不得混用消息和帖子")
		}
		delete(target, "post_id")
	}
	body["deadline_ms"] = float64(1)
	if err := api.ValidateToolCall(body); err == nil {
		t.Fatal("未拒绝过期请求")
	}
}

func TestMCPAppsIM(t *testing.T) {
	for _, tc := range []struct {
		target MCPAppPost
		fields string
	}{
		{MCPAppPost{Account: "alice@example", MessageID: "81"}, `"account":"alice@example"`},
		{MCPAppPost{GroupID: "51", MessageID: "81"}, `"group_id":"51"`},
	} {
		body := `{` + tc.fields + `,"message_id":"81","client_card_id":"42","title":"审批","resource":{"resourceId":"f","uri":"ui://x","sha256":"` + mcpTestDigest + `"},"result":{"content":[{"type":"text","text":"等待审批"}]}}`
		_, err := mcpTestRequest(t, "reply", body, `{"errcode":0,"datas":{"card_id":"c","version":1}}`, func(api *MCPAppsAPI) (APIResponse, error) {
			return api.ReplyCard(context.Background(), tc.target, ReplyMCPAppCardOptions{ClientCardID: "42", Title: "审批", Resource: MCPAppResource{ResourceID: "f", SHA256: mcpTestDigest, URI: "ui://x"}, Result: mcpTestResult()})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
