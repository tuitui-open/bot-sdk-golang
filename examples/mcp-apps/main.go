package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io/ioutil"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	tuitui "github.com/tuitui-open/bot-sdk-golang"
	"github.com/tuitui-open/bot-sdk-golang/internal/dotenv"
)

const title = "采购审批"

type approval struct {
	api                  *tuitui.MCPAppsAPI
	appID, approver, dir string
	resource             tuitui.MCPAppResource
}

func main() {
	useHTTP := flag.Bool("http", false, "在 127.0.0.1:8080/callback 接收 HTTP 回调")
	flag.Parse()
	if err := dotenv.LoadClosest(); err != nil {
		log.Fatal(err)
	}
	id, secret := os.Getenv("TUITUI_BOT_APPID"), os.Getenv("TUITUI_BOT_SECRET")
	approver := os.Getenv("MCP_APP_APPROVER")
	if id == "" || secret == "" || approver == "" {
		log.Fatal("请填写机器人凭证和审批人完整账号 MCP_APP_APPROVER")
	}
	options := &tuitui.ClientOptions{
		APIBaseURL:       strings.TrimSpace(os.Getenv("TUITUI_BOT_API_BASE_URL")),
		WebSocketBaseURL: strings.TrimSpace(os.Getenv("TUITUI_BOT_WEBSOCKET_BASE_URL")),
	}
	if !*useHTTP && (options.APIBaseURL == "") != (options.WebSocketBaseURL == "") {
		log.Fatal("使用自定义环境时，请同时填写 HTTP 和 WS 基址")
	}
	bot := tuitui.NewClient(id, secret, options)
	html, err := ioutil.ReadFile("examples/mcp-apps/approval.html")
	if err != nil {
		log.Fatal(err)
	}
	ctx := context.Background()
	file, err := bot.File.Upload(ctx, html, &tuitui.UploadOptions{Filename: "approval.html", ContentType: "text/html"})
	if err != nil {
		log.Fatal("上传审批模板失败")
	}
	app := approval{api: bot.MCPApps, appID: id, approver: approver, dir: ".mcp-apps-sample",
		resource: tuitui.MCPAppResource{ResourceID: file.FID, SHA256: fmt.Sprintf("%x", sha256.Sum256(html)), URI: "ui://approval/detail"},
	}
	if err := os.MkdirAll(app.dir, 0700); err != nil {
		log.Fatal(err)
	}
	receive := func(body tuitui.EventBody) {
		go func() {
			if err := app.handle(ctx, body); err != nil {
				log.Print("处理审批事件失败")
			}
		}()
	}
	if *useHTTP {
		log.Fatal(serveWebhook(id, secret, receive))
	}
	bot.Event.Subscribe(ctx, &tuitui.SubscribeOptions{
		OnEvent: receive, OnError: func(error) { log.Print("接收审批事件失败") },
	})
	select {}
}

func result(text string) tuitui.MCPAppResult {
	return tuitui.MCPAppResult{"content": []map[string]string{{"type": "text", "text": text}}}
}

func (a approval) handle(ctx context.Context, body tuitui.EventBody) error {
	switch body["event"] {
	case tuitui.EventMCPAppToolCall:
		return a.onTool(ctx, body)
	case tuitui.EventTeamsPostCreate:
		data, _ := body["data"].(map[string]interface{})
		author, _ := body["user_account"].(string)
		if data["at_me"] != true || author == "" {
			return nil
		}
		var post tuitui.MCPAppPost
		post.TeamID, _ = data["team_id"].(string)
		post.ChannelID, _ = data["channel_id"].(string)
		post.PostID, _ = data["post_id"].(string)
		sent := a.record("sent", post.PostID)
		if _, err := os.Stat(sent); !os.IsNotExist(err) {
			return err
		}
		path := a.record("post", post.PostID)
		var job struct {
			Author     string
			DeliveryID string
			Selections interface{}
		}
		raw, err := ioutil.ReadFile(path)
		if os.IsNotExist(err) {
			batch, err := a.api.ClaimContext(ctx, post)
			if err != nil {
				return err
			}
			job.Author, job.Selections = author, batch["selections"]
			job.DeliveryID, _ = batch["delivery_id"].(string)
			if job.DeliveryID != "" {
				actor := batch["actor"].(map[string]interface{})
				if actor["account"] != author || batch["deadline_ms"].(float64) <= float64(time.Now().UnixNano()/1e6) {
					return fmt.Errorf("个人选择已过期或账号不符")
				}
			}
			if first, err := storeOnce(path, job); err != nil || !first {
				return err
			}
		} else if err != nil {
			return err
		} else if err := json.Unmarshal(raw, &job); err != nil {
			return err
		}
		if job.DeliveryID != "" {
			accepted := a.record("accepted", job.DeliveryID)
			if _, err := os.Stat(accepted); os.IsNotExist(err) {
				if _, err = a.api.AcceptSelections(ctx, job.DeliveryID); err != nil {
					return err
				}
				if _, err = storeOnce(accepted, true); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
		_, err = a.api.ReplyCard(ctx, post, tuitui.ReplyMCPAppCardOptions{
			ClientCardID: "approval-" + post.PostID, Title: title, Resource: a.resource,
			Result: result("等待审批"), AllowSelection: true,
			Tools: []tuitui.MCPAppTool{
				{Name: "approval.status", Title: "查询状态", ReadOnly: true},
				{Name: "approval.submit", Title: "提交审批"},
			},
		})
		if err == nil {
			_, err = storeOnce(sent, true)
		}
		return err
	}
	return nil
}

func (a approval) onTool(ctx context.Context, body tuitui.EventBody) error {
	if err := a.api.ValidateToolCall(body); err != nil {
		return err
	}
	requestID := body["request_id"].(string)
	// HTTP 和 WS 只允许一个入口办理，进行中的重复投递不抢发回执。
	path := a.record("tool", requestID)
	pending := path + ".pending"
	if err := os.Mkdir(pending, 0700); err != nil {
		if os.IsExist(err) {
			return nil
		}
		return err
	}
	defer os.Remove(pending)
	if raw, err := ioutil.ReadFile(path); err == nil {
		var saved tuitui.MCPAppToolOutcome
		if err := json.Unmarshal(raw, &saved); err != nil {
			return err
		}
		_, err = a.api.CompleteTool(ctx, requestID, saved)
		return err
	} else if !os.IsNotExist(err) {
		return err
	}

	id, ok := body["context"].(map[string]interface{})["post_id"].(string)
	if !ok {
		return nil
	}
	actor := body["actor"].(map[string]interface{})["account"]
	tool := body["tool"].(map[string]interface{})
	submit := tool["name"] == "approval.submit" && tool["arguments"].(map[string]interface{})["decision"] == "approve"
	_, err := os.Stat(a.record("post", id))
	bound := body["client_card_id"] == "approval-"+id && err == nil
	outcome := tuitui.MCPAppToolOutcome{Error: &tuitui.MCPAppError{Code: "denied", Message: "当前账号无权执行"}}
	approved := a.record("approved", id)
	changed := false
	if bound && tool["name"] == "approval.status" {
		status := "等待审批"
		if info, err := os.Lstat(approved); err == nil {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("审批记录无效")
			}
			status = "已通过"
		} else if !os.IsNotExist(err) {
			return err
		}
		outcome = tuitui.MCPAppToolOutcome{Result: result(status)}
	} else if bound && submit && actor == a.approver {
		changed, err = storeOnce(approved, requestID)
		if err != nil {
			return err
		}
		outcome = tuitui.MCPAppToolOutcome{Result: result("审批已通过，回执编号 " + requestID)}
	}
	if _, err := storeOnce(path, outcome); err != nil {
		return err
	}
	_, receiptErr := a.api.CompleteTool(ctx, requestID, outcome)
	if changed {
		if _, err := a.api.UpdateCard(ctx, tuitui.UpdateMCPAppCardOptions{CardID: body["card_id"].(string), ExpectedVersion: 1, Title: title, Result: result("已通过")}); err != nil {
			return err
		}
	}
	return receiptErr
}

// 同一台机器的 HTTP、WS 进程共用示例目录。生产环境由业务数据库保证跨节点去重。
func (a approval) record(kind, id string) string {
	return filepath.Join(a.dir, fmt.Sprintf("%s-%x.json", kind, sha256.Sum256([]byte(a.appID+"\x00"+id))))
}

// 先完整写入临时文件，再用硬链接原子创建记录，避免覆盖同一请求或读到半份内容。
func storeOnce(path string, value interface{}) (bool, error) {
	file, err := ioutil.TempFile(filepath.Dir(path), "pending-")
	if err != nil {
		return false, err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(value)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return false, err
	}
	err = os.Link(file.Name(), path)
	if os.IsExist(err) {
		if info, statErr := os.Lstat(path); statErr == nil && info.Mode().IsRegular() {
			return false, nil
		}
	}
	return err == nil, err
}
