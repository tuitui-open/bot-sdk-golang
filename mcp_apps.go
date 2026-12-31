package tuitui

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"strings"
	"time"
)

// MCPAppsAPI 提供共享卡片、个人选择和私有工具回执。
type MCPAppsAPI struct{ http *httpAPI }

type MCPAppPost struct {
	TeamID    string `json:"team_id,omitempty"`
	ChannelID string `json:"channel_id,omitempty"`
	PostID    string `json:"post_id,omitempty"`
	Account   string `json:"account,omitempty"`
	GroupID   string `json:"group_id,omitempty"`
	MessageID string `json:"message_id,omitempty"`
}

type MCPAppResource struct {
	ResourceID string                 `json:"resourceId"`
	SHA256     string                 `json:"sha256"`
	URI        string                 `json:"uri"`
	Meta       map[string]interface{} `json:"_meta,omitempty"`
}

type MCPAppTool struct {
	Name     string `json:"name"`
	Title    string `json:"title"`
	ReadOnly bool   `json:"readOnly"`
}

// MCPAppResult 必须包含 content 数组，保留 structuredContent、isError 等 MCP 字段。
type MCPAppResult map[string]interface{}

type ReplyMCPAppCardOptions struct {
	ClientCardID      string                 `json:"client_card_id"`
	Title             string                 `json:"title"`
	Resource          MCPAppResource         `json:"resource"`
	Result            MCPAppResult           `json:"result"`
	ToolInput         map[string]interface{} `json:"tool_input,omitempty"`
	Tools             []MCPAppTool           `json:"tools,omitempty"`
	AllowSelection    bool                   `json:"allow_selection,omitempty"`
	ActionsExpireAtMS int64                  `json:"actions_expire_at_ms,omitempty"`
}

type UpdateMCPAppCardOptions struct {
	CardID          string                 `json:"card_id"`
	ExpectedVersion int64                  `json:"expected_version"`
	Title           string                 `json:"title"`
	Result          MCPAppResult           `json:"result"`
	ToolInput       map[string]interface{} `json:"tool_input,omitempty"`
}

type MCPAppError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type MCPAppToolOutcome struct {
	Result MCPAppResult `json:"result,omitempty"`
	Error  *MCPAppError `json:"error,omitempty"`
}

func mcpText(values ...interface{}) bool {
	for _, v := range values {
		text, ok := v.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return false
		}
	}
	return true
}

const mcpMaxInteger = 1<<53 - 1

func mcpInteger(value interface{}) bool {
	n, ok := value.(float64)
	return ok && math.Trunc(n) == n && math.Abs(n) <= mcpMaxInteger
}

func (r MCPAppResult) hasContent() bool {
	value := reflect.ValueOf(r["content"])
	return value.Kind() == reflect.Array || (value.Kind() == reflect.Slice && !value.IsNil() && value.Type().Elem().Kind() != reflect.Uint8)
}

func (p MCPAppPost) validate() error {
	if p.Account != "" || p.GroupID != "" || p.MessageID != "" || !mcpText(p.TeamID, p.ChannelID, p.PostID) {
		return fmt.Errorf("[tuitui] MCP Apps 需要 team_id、channel_id 和 post_id")
	}
	return nil
}

func mcpInvalid(endpoint, fields string) error {
	return &APIError{Endpoint: endpoint, Message: endpoint + " 返回无效的 " + fields}
}

// ReplyCard 在频道帖子、单聊或群聊消息下发布共享快照。返回值为服务端的 datas。
func (a *MCPAppsAPI) ReplyCard(ctx context.Context, post MCPAppPost, card ReplyMCPAppCardOptions) (APIResponse, error) {
	if post.MessageID != "" {
		if !mcpText(post.MessageID) || mcpText(post.Account) == mcpText(post.GroupID) || post.TeamID != "" || post.ChannelID != "" || post.PostID != "" {
			return nil, fmt.Errorf("[tuitui] MCP Apps 需要 message_id 和单聊账号或群 ID")
		}
	} else if err := post.validate(); err != nil {
		return nil, err
	}
	if !mcpText(card.ClientCardID, card.Resource.ResourceID, card.Resource.SHA256, card.Resource.URI) {
		return nil, fmt.Errorf("[tuitui] 需要 client_card_id 和 resource 的 resourceId、sha256、uri")
	}
	payload := struct {
		MCPAppPost
		ReplyMCPAppCardOptions
	}{post, card}
	return a.save(ctx, "/agent/mcp-app/reply", card.Title, card.Result, payload)
}

// UpdateCard 只更新原卡的共享标题、输入和结果。
func (a *MCPAppsAPI) UpdateCard(ctx context.Context, card UpdateMCPAppCardOptions) (APIResponse, error) {
	if !mcpText(card.CardID) || card.ExpectedVersion < 1 || card.ExpectedVersion > mcpMaxInteger {
		return nil, fmt.Errorf("[tuitui] 需要 card_id 和正整数 expected_version")
	}
	return a.save(ctx, "/agent/mcp-app/update", card.Title, card.Result, card)
}

func (a *MCPAppsAPI) save(ctx context.Context, endpoint, title string, result MCPAppResult, payload interface{}) (APIResponse, error) {
	if !mcpText(title) || !result.hasContent() {
		return nil, fmt.Errorf("[tuitui] 需要 title 和 result.content")
	}
	response, err := a.http.post(ctx, endpoint, payload)
	if err != nil {
		return nil, err
	}
	data, _ := response["datas"].(map[string]interface{})
	version, _ := data["version"].(float64)
	if !mcpText(data["card_id"]) || !mcpInteger(version) || version < 1 {
		return nil, mcpInvalid(endpoint, "card_id 或 version")
	}
	return data, nil
}

// ClaimContext 用本轮新帖领取个人选择，应用核对发帖账号、可靠接手后再确认。
func (a *MCPAppsAPI) ClaimContext(ctx context.Context, post MCPAppPost) (APIResponse, error) {
	const endpoint = "/agent/mcp-app/context"
	if err := post.validate(); err != nil {
		return nil, err
	}
	response, err := a.http.post(ctx, endpoint, post)
	if err != nil {
		return nil, err
	}
	data, _ := response["datas"].(map[string]interface{})
	selections, ok := data["selections"].([]interface{})
	if !ok {
		return nil, mcpInvalid(endpoint, "selections")
	}
	if _, hasDelivery := data["delivery_id"]; len(selections) == 0 && !hasDelivery {
		return data, nil
	}
	actor, _ := data["actor"].(map[string]interface{})
	if len(selections) == 0 || !mcpText(data["delivery_id"], actor["account"]) || !mcpInteger(data["deadline_ms"]) {
		return nil, mcpInvalid(endpoint, "delivery_id、deadline_ms 或 actor.account")
	}
	for _, selection := range selections {
		item, _ := selection.(map[string]interface{})
		if _, ok := item["content"].([]interface{}); !ok || !mcpText(item["card_id"], item["client_card_id"], item["post_id"], item["version"]) {
			return nil, mcpInvalid(endpoint, "选择的 card_id、client_card_id、post_id、version 或 content")
		}
	}
	return data, nil
}

// ValidateToolCall 检查已确认来源的回调正文，保留原始字段。应用自行鉴权和去重。
func (a *MCPAppsAPI) ValidateToolCall(body EventBody) error {
	actor, _ := body["actor"].(map[string]interface{})
	if body["event"] != EventMCPAppToolCall || !mcpText(actor["account"]) {
		return fmt.Errorf("[tuitui] mcp_app_tool_call 需要 actor.account")
	}
	deadline, _ := body["deadline_ms"].(float64)
	if !mcpInteger(deadline) || deadline <= float64(unixMilli(time.Now())) {
		return fmt.Errorf("[tuitui] deadline_ms 无效或已过期")
	}
	post, _ := body["context"].(map[string]interface{})
	tool, _ := body["tool"].(map[string]interface{})
	args, _ := tool["arguments"].(map[string]interface{})
	validTarget := mcpText(post["team_id"], post["channel_id"], post["topic_post_id"], post["post_id"]) &&
		post["account"] == nil && post["group_id"] == nil
	if mcpText(post["message_id"]) {
		validTarget = mcpText(post["account"]) != mcpText(post["group_id"]) &&
			post["team_id"] == nil && post["channel_id"] == nil && post["topic_post_id"] == nil && post["post_id"] == nil
	}
	if args == nil || !validTarget || !mcpText(body["request_id"], body["card_id"], body["client_card_id"], tool["name"]) {
		return fmt.Errorf("[tuitui] 需要 request_id、card_id、client_card_id、context 和 tool")
	}
	return nil
}

// CompleteTool 将工具结果或业务拒绝回传给本次操作页面。
func (a *MCPAppsAPI) CompleteTool(ctx context.Context, requestID string, outcome MCPAppToolOutcome) (APIResponse, error) {
	if !mcpText(requestID) || (outcome.Result == nil) == (outcome.Error == nil) ||
		(outcome.Result != nil && !outcome.Result.hasContent()) ||
		(outcome.Error != nil && !mcpText(outcome.Error.Code, outcome.Error.Message)) {
		return nil, fmt.Errorf("[tuitui] 需要 request_id，且 result 与 error 必须二选一")
	}
	payload := struct {
		Kind      string `json:"kind"`
		RequestID string `json:"request_id"`
		MCPAppToolOutcome
	}{"tool_result", requestID, outcome}
	return a.complete(ctx, payload)
}

// AcceptSelections 只确认本批次的个人选择。
func (a *MCPAppsAPI) AcceptSelections(ctx context.Context, deliveryID string) (APIResponse, error) {
	if !mcpText(deliveryID) {
		return nil, fmt.Errorf("[tuitui] 需要 delivery_id")
	}
	return a.complete(ctx, map[string]string{"kind": "selection_accepted", "delivery_id": deliveryID})
}

func (a *MCPAppsAPI) complete(ctx context.Context, payload interface{}) (APIResponse, error) {
	const endpoint = "/agent/mcp-app/complete"
	response, err := a.http.post(ctx, endpoint, payload)
	if err != nil {
		return nil, err
	}
	data, _ := response["datas"].(map[string]interface{})
	if data["accepted"] != true {
		return nil, mcpInvalid(endpoint, "accepted")
	}
	return data, nil
}
