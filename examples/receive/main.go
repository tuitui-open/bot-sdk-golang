package main

import (
	"context"
	"encoding/json"
	"log"
	"os"

	tuitui "github.com/tuitui-open/bot-sdk-golang"
	"github.com/tuitui-open/bot-sdk-golang/internal/dotenv"
)

func main() {
	if err := dotenv.LoadClosest(); err != nil {
		log.Fatal(err)
	}
	appID := os.Getenv("TUITUI_BOT_APPID")
	appSecret := os.Getenv("TUITUI_BOT_SECRET")
	client := tuitui.NewClient(appID, appSecret, nil)
	client.Event.Subscribe(context.Background(), &tuitui.SubscribeOptions{
		OnConnected: func() {
			log.Printf("tuitui bot(%s) 已连接websocket，正在监听事件", appID)
		},
		OnEvent: func(body tuitui.EventBody) {
			printMessage(body, client.Event)
		},
		OnError: func(err error) {
			log.Printf("tuitui websocket: %v", err)
		},
	})
	select {}
}

func printMessage(body tuitui.EventBody, eventAPI *tuitui.EventAPI) {
	eventName, _ := body["event"].(string)
	if eventName == tuitui.EventMCPAppToolCall {
		log.Printf("收到事件 %s", eventName)
		return
	}
	rawJSON, _ := json.MarshalIndent(body, "", "  ")
	// 客户端类型编码见 tuitui 包导出的 DeviceType* 常量。
	// PC 端可用 eventAPI.IsPCDevice(body.DeviceType())。
	// App 端可用 eventAPI.IsMobileDevice(body.DeviceType())。
	log.Printf("%s 收到事件: %s, 来自客户端类型:%s\n%s", body.BotName(), eventName, body.DeviceType(), rawJSON)
	switch eventName {
	case tuitui.EventSingleChat:
		data := body["data"].(map[string]interface{})
		log.Printf(
			"收到单聊消息，来自:%s 解析文本:%s",
			body["user_account"],
			eventAPI.RenderMessageBody(data),
		)
	case tuitui.EventGroupChat:
		data := body["data"].(map[string]interface{})
		log.Printf(
			"收到群聊(%s)消息，来自:%s 是否@自己:%t 解析文本:%s",
			body["group_id"],
			body["user_account"],
			data["at_me"],
			eventAPI.RenderMessageBody(data),
		)
	case tuitui.EventTeamsPostCreate:
		data := body["data"].(map[string]interface{})
		log.Printf(
			"收到团队(%s)-频道(%s)消息，来自:%s 是否@自己:%t 解析文本:%s",
			data["team_id"],
			data["channel_id"],
			body["user_account"],
			data["at_me"],
			data["content"],
		)
	}
}
