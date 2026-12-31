package main

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"

	tuitui "github.com/tuitui-open/bot-sdk-golang"
)

func Test工具事件只打印类型(t *testing.T) {
	var output bytes.Buffer
	log.SetOutput(&output)
	defer log.SetOutput(os.Stderr)
	body := tuitui.EventBody{
		"event": tuitui.EventMCPAppToolCall,
		"actor": map[string]interface{}{"account": "alice@example.test"},
		"tool":  map[string]interface{}{"arguments": map[string]interface{}{"key": "secret"}},
	}
	printMessage(body, nil)
	line := output.String()
	if !strings.Contains(line, tuitui.EventMCPAppToolCall) || strings.Contains(line, "alice") || strings.Contains(line, "secret") {
		t.Fatal("工具事件只应记录类型")
	}
}
