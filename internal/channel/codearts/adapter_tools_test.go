package codearts

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/channel/codearts/auth"
)

// fakeCreds 满足 CredentialSource。
type fakeCreds struct{ acct *auth.Auth }

func (f *fakeCreds) Any(ctx context.Context) (string, *auth.Auth, error) {
	return "acct-1", f.acct, nil
}
func (f *fakeCreds) For(ctx context.Context, uid string) (*auth.Auth, error) {
	return f.acct, nil
}

func newFakeAccount() *auth.Auth {
	return auth.New("u-1", "tester", "d-1", "sts-token", "AK", "SK",
		time.Now().Add(time.Hour).Format(time.RFC3339), "rt", "verifier")
}

// 这组用例守的是「协议特性有没有真的透过去」——之前只测过单轮 chat，
// tools/tool_choice 被静默丢弃都没被发现（线上表现是模型回"我没有工具"）。
func TestAdapterForwardsToolsAndStableChatID(t *testing.T) {
	var mu sync.Mutex
	bodies := []map[string]any{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		mu.Lock()
		bodies = append(bodies, m)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"))
	}))
	defer srv.Close()

	a := NewAdapter(NewWithChatEndpoint(10*time.Second, srv.URL), &fakeCreds{acct: newFakeAccount()})

	tools := []map[string]any{{
		"type": "function",
		"function": map[string]any{
			"name":       "Bash",
			"parameters": map[string]any{"type": "object"},
		},
	}}
	body, _ := json.Marshal(map[string]any{
		"messages":    []map[string]any{{"role": "user", "content": "run ls"}},
		"tools":       tools,
		"tool_choice": "auto",
		"temperature": 0.2,
		"max_tokens":  256,
	})

	for i := 0; i < 2; i++ {
		if err := a.Chat(context.Background(), "", "GLM-5.3-Flash", body, io.Discard); err != nil {
			t.Fatalf("chat #%d: %v", i, err)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("期望 2 次上游调用，实际 %d", len(bodies))
	}
	for i, b := range bodies {
		if _, ok := b["tools"]; !ok {
			t.Errorf("第 %d 次请求丢了 tools", i+1)
		}
		if b["tool_choice"] != "auto" {
			t.Errorf("第 %d 次请求 tool_choice 未透传：%v", i+1, b["tool_choice"])
		}
		if b["temperature"] == nil || b["max_tokens"] == nil {
			t.Errorf("第 %d 次请求采样参数未透传：%v", i+1, b)
		}
		if b["stream"] != true {
			t.Errorf("上游请求必须是流式，实际 %v", b["stream"])
		}
	}
	// 同一轮对话（首条 user 相同）必须复用同一个会话 id，否则会耗尽上游并发名额
	if bodies[0]["chat_id"] != bodies[1]["chat_id"] {
		t.Errorf("chat_id 不稳定：%v vs %v", bodies[0]["chat_id"], bodies[1]["chat_id"])
	}
	if bodies[0]["chat_id"] == "" {
		t.Error("chat_id 为空——会每次新建上游会话")
	}
}

func TestDeriveChatIDStableAndDistinct(t *testing.T) {
	a := deriveChatID([]ChatMessage{{Role: "user", Content: "run ls"}})
	b := deriveChatID([]ChatMessage{{Role: "user", Content: "run ls"}})
	c := deriveChatID([]ChatMessage{{Role: "user", Content: "run df"}})
	if a != b {
		t.Error("同一首条消息应派生同一 id")
	}
	if a == c {
		t.Error("不同首条消息应派生不同 id")
	}
	if a == "" {
		t.Error("id 不能为空")
	}
}

func TestIsSessionCapErr(t *testing.T) {
	if isSessionCapErr(nil) {
		t.Error("nil 不应该判定为并发上限")
	}
	if !isSessionCapErr(errString(`code=400 ... "error_code":"TM.00001041"`)) {
		t.Error("TM.00001041 应被识别")
	}
	if isSessionCapErr(errString("some other error")) {
		t.Error("其它错误不应误判")
	}
}

type errString string

func (e errString) Error() string { return string(e) }
