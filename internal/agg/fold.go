// fold.go 把上游 SSE 折成非流式响应（含 tool_calls）。
//
// 之前的聚合只拼 delta.content，模型只调工具不产正文时 content 为空，
// 于是被我们误判成 empty_response —— 客户端拿不到 tool_calls。
package agg

import (
	"encoding/json"
	"strings"
)

type foldedReply struct {
	Content   string
	ToolCalls []map[string]any
	Finish    string
}

// foldSSE 解析 "data: {...}" 帧，累计正文、工具调用（按 index 合并 arguments）与 finish_reason。
func foldSSE(raw string) foldedReply {
	var out foldedReply
	// index -> 累加中的工具调用
	calls := map[int]map[string]any{}
	order := []int{}

	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var frame struct {
			Choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    *int   `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
		}
		if err := json.Unmarshal([]byte(payload), &frame); err != nil {
			continue
		}
		for _, ch := range frame.Choices {
			if ch.Delta.Content != "" {
				out.Content += ch.Delta.Content
			}
			for _, tc := range ch.Delta.ToolCalls {
				idx := 0
				if tc.Index != nil {
					idx = *tc.Index
				}
				cur, ok := calls[idx]
				if !ok {
					cur = map[string]any{"index": idx, "type": "function"}
					if tc.ID != "" {
						cur["id"] = tc.ID
					}
					cur["function"] = map[string]any{"name": "", "arguments": ""}
					calls[idx] = cur
					order = append(order, idx)
				}
				if tc.ID != "" {
					cur["id"] = tc.ID
				}
				fn := cur["function"].(map[string]any)
				if tc.Function.Name != "" && fn["name"] == "" {
					fn["name"] = tc.Function.Name
				}
				if tc.Function.Arguments != "" {
					fn["arguments"] = fn["arguments"].(string) + tc.Function.Arguments
				}
			}
			if ch.FinishReason != "" {
				out.Finish = ch.FinishReason
			}
		}
	}

	for _, idx := range order {
		c := calls[idx]
		if _, ok := c["id"]; !ok {
			c["id"] = "call_agg"
		}
		out.ToolCalls = append(out.ToolCalls, c)
	}
	return out
}
