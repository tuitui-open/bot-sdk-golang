//go:build e2e
// +build e2e

package e2e

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"testing"
	"time"

	tuitui "github.com/tuitui-open/bot-sdk-golang"
)

func TestMCPApps普通机器人在自己的帖子上发卡重试和更新(t *testing.T) {
	requireEnv(t, "TUITUI_BOT_APPID", "TUITUI_BOT_SECRET", "TARGET_TEAM", "TARGET_CHANNEL")
	bot := tuitui.NewClient(os.Getenv("TUITUI_BOT_APPID"), os.Getenv("TUITUI_BOT_SECRET"), &tuitui.ClientOptions{
		APIBaseURL: os.Getenv("TUITUI_BOT_API_BASE_URL"),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	id := fmt.Sprintf("go-mcp-app-%d", time.Now().UnixNano())
	post := tuitui.MCPAppPost{TeamID: os.Getenv("TARGET_TEAM"), ChannelID: os.Getenv("TARGET_CHANNEL")}
	response, err := bot.Teams.SendPost(ctx, tuitui.SendPostOptions{TeamID: post.TeamID, ChannelID: post.ChannelID, Text: id})
	if err != nil {
		t.Fatal(err)
	}
	post.PostID = requireResponseID(t, response, "post_id", "msgid")
	html := []byte("<!doctype html><title>MCP App</title><p>SDK</p>")
	file, err := bot.File.Upload(ctx, html, &tuitui.UploadOptions{Filename: "card.html", ContentType: "text/html"})
	if err != nil {
		t.Fatal(err)
	}
	card := tuitui.ReplyMCPAppCardOptions{
		ClientCardID: id, Title: "SDK 展示卡",
		Resource: tuitui.MCPAppResource{ResourceID: file.FID, SHA256: fmt.Sprintf("%x", sha256.Sum256(html)), URI: "ui://sdk/card"},
		Result:   tuitui.MCPAppResult{"content": []interface{}{map[string]interface{}{"type": "text", "text": "初始"}}},
	}
	first, err := bot.MCPApps.ReplyCard(ctx, post, card)
	if err != nil || first["version"] != float64(1) {
		t.Fatalf("发卡失败 %v", err)
	}
	again, err := bot.MCPApps.ReplyCard(ctx, post, card)
	if err != nil || again["card_id"] != first["card_id"] {
		t.Fatalf("发卡重试未命中原卡 %v", err)
	}
	updated, err := bot.MCPApps.UpdateCard(ctx, tuitui.UpdateMCPAppCardOptions{
		CardID: first["card_id"].(string), ExpectedVersion: 1, Title: card.Title,
		Result: tuitui.MCPAppResult{"content": []interface{}{map[string]interface{}{"type": "text", "text": "更新"}}},
	})
	if err != nil || updated["card_id"] != first["card_id"] || updated["version"] != float64(2) {
		t.Fatalf("更新共享卡片失败 %v", err)
	}
}
