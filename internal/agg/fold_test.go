package agg

import "testing"

// 守非流式聚合：工具调用必须能穿过 fold（之前只拼正文，导致 502）。
func TestFoldSSEToolCalls(t *testing.T) {
	raw := "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c1\",\"type\":\"function\",\"function\":{\"name\":\"Bash\",\"arguments\":\"{\\\"comm\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"and\\\":\\\"ls\\\"}\"}}]}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n" +
		"data: [DONE]\n\n"

	r := foldSSE(raw)
	if len(r.ToolCalls) != 1 {
		t.Fatalf("期望 1 个 tool_call，实际 %d", len(r.ToolCalls))
	}
	fn := r.ToolCalls[0]["function"].(map[string]any)
	if fn["name"] != "Bash" {
		t.Errorf("工具名丢失：%v", fn["name"])
	}
	if fn["arguments"] != `{"command":"ls"}` {
		t.Errorf("arguments 未正确拼接：%v", fn["arguments"])
	}
	if r.Finish != "tool_calls" {
		t.Errorf("finish_reason 未保留：%q", r.Finish)
	}
}

func TestFoldSSEContentOnly(t *testing.T) {
	raw := "data: {\"choices\":[{\"delta\":{\"content\":\"he\"}}]}\n\n" +
		"data: {\"choices\":[{\"delta\":{\"content\":\"llo\"},\"finish_reason\":\"stop\"}]}\n\n"
	r := foldSSE(raw)
	if r.Content != "hello" {
		t.Errorf("正文拼接错误：%q", r.Content)
	}
	if len(r.ToolCalls) != 0 {
		t.Error("不应有 tool_calls")
	}
	if r.Finish != "stop" {
		t.Errorf("finish 应为 stop，实际 %q", r.Finish)
	}
}

func TestFoldSSEEmpty(t *testing.T) {
	r := foldSSE("data: [DONE]\n\n: heartbeat\n")
	if r.Content != "" || len(r.ToolCalls) != 0 {
		t.Error("空流应该折叠成空结果")
	}
}
