// adapter.go 薄转接层：把"照抄进来的参照实现"接到网关的 channel.Adapter 接口上。
//
// 这里不实现任何协议逻辑——协议全在同目录的 client.go/models.go/signer.go/dpop.go/sse.go
// 里，原样照抄（只改包名与 import 路径）。本文件只做三件事：
//   1. 把我们的凭据记录转成参照实现的 auth.Auth
//   2. 把 OpenA I请求体转成它的 ChatMessage
//   3. 把它的 SSE 流原样写到调用方
package codearts

import (
	"encoding/hex"
	"crypto/sha1"
	"fmt"
	"sync"
	"time"
	"context"
	"encoding/json"
	"io"
	"strings"

	"github.com/misakano7545/workbuddy2api-panel/internal/channel"
	"github.com/misakano7545/workbuddy2api-panel/internal/channel/codearts/auth"
)

// CredentialSource 凭据来源（由 creds 包实现）。
type CredentialSource interface {
	// Any 返回任意可用账号（平台内选号；P4 接统一调度后由上层指定具体账号）。
	Any(ctx context.Context) (uid string, acct *auth.Auth, err error)
	// For 返回指定账号。
	For(ctx context.Context, uid string) (*auth.Auth, error)
}

// Adapter 码道通道适配器。
type Adapter struct {
	client *Client
	creds  CredentialSource
}

// NewAdapter 构造。client 为 nil 时用参照实现的默认构造（120s 超时）。
func NewAdapter(c *Client, src CredentialSource) *Adapter {
	if c == nil {
		c = New(0)
	}
	return &Adapter{client: c, creds: src}
}

// Kind 实现 channel.Adapter。
func (a *Adapter) Kind() channel.Kind { return channel.KindCodeArts }

// Models 实现 channel.Adapter。码道没有单价，CostKnown 恒为 false。
func (a *Adapter) Models(ctx context.Context) ([]channel.ModelInfo, error) {
	_, acct, err := a.creds.Any(ctx)
	if err != nil {
		return nil, err
	}
	infos, err := a.client.FetchModels(acct)
	if err != nil {
		return nil, err
	}
	out := make([]channel.ModelInfo, 0, len(infos))
	for _, m := range infos {
		// 上游 /v1/model/builtin 会给出 name/contextWindow/maxTokens/desc，
		// 之前只取了 ID，导致面板模型页这几列是空的。
		out = append(out, channel.ModelInfo{
			ID:            m.ID,
			CostKnown:     false,
			Name:          m.Name,
			Description:   m.Desc,
			ContextWindow: m.ContextWindow,
			MaxTokens:     m.MaxTokens,
		})
	}
	return out, nil
}

// Chat 实现 channel.Adapter：上游 SSE 原样透传（不重新解析、不重新拼帧）。
func (a *Adapter) Chat(ctx context.Context, accountID, model string, body []byte, w io.Writer) error {
	var acct *auth.Auth
	var err error
	if strings.TrimSpace(accountID) == "" {
		_, acct, err = a.creds.Any(ctx)
	} else {
		acct, err = a.creds.For(ctx, accountID)
	}
	if err != nil {
		return err
	}

	var req struct {
		Messages        []ChatMessage    `json:"messages"`
		ChatID          string           `json:"chat_id"`
		SessionID       string           `json:"session_id"`
		Tools           []map[string]any `json:"tools"`
		ToolChoice      any              `json:"tool_choice"`
		Temperature     *float64         `json:"temperature"`
		TopP            *float64         `json:"top_p"`
		MaxTokens       *int             `json:"max_tokens"`
		ReasoningEffort string           `json:"reasoning_effort"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			return err
		}
	}

	// 没有 chat_id 就派一个稳定 id，避免每次都新建上游会话（见 deriveChatID）
	if strings.TrimSpace(req.ChatID) == "" {
		req.ChatID = deriveChatID(req.Messages)
	}

	// 把实际使用的账号上报给中间件，请求日志才能显示"平台 + 账号"
	channel.ReportUsage(ctx, channel.Usage{Account: acct.UserName})

	cred := SignCredential{
		AccessKeyID:     acct.AccessKeyID,
		SecretAccessKey: acct.SecretAccessKey,
		SecurityToken:   acct.CloudDragonTok,
	}
	if resolved := resolveModel(model); resolved != model {
		Log("模型已下线，改写为现役 id：%s → %s", model, resolved)
		model = resolved
		// 让中间件把它记成 model_eff，请求日志能看到真实调用的是哪个
		channel.ReportUsage(ctx, channel.Usage{Model: model})
	}
	opts := ChatOptions{
		Tools:           req.Tools,
		ToolChoice:      req.ToolChoice,
		Temperature:     req.Temperature,
		TopP:            req.TopP,
		MaxTokens:       req.MaxTokens,
		ReasoningEffort: req.ReasoningEffort,
	}
	release := acquireSlot(acct.UserName)
	defer release()

	rc, err := a.client.ChatStreamWithOptions(ctx, req.ChatID, req.Messages, "", cred, acct.UserName, model, opts, false)
	// 上游按账号限 3 个并发会话（TM.00001041）。会话释放有延迟，单次重试不够，
	// 这里退避重试 3 次；仍失败就给一句人话，别把内部配额码甩给客户端。
	for _, wait := range []time.Duration{1500 * time.Millisecond, 3 * time.Second, 5 * time.Second} {
		if !isSessionCapErr(err) {
			break
		}
		time.Sleep(wait)
		rc, err = a.client.ChatStreamWithOptions(ctx, req.ChatID, req.Messages, "", cred, acct.UserName, model, opts, false)
	}
	if isSessionCapErr(err) {
		return fmt.Errorf("码道上游并发会话数已达上限（每账号 3 个）：请稍后重试，或在码道网页端关闭多余会话")
	}
	if err != nil {
		return err
	}
	defer rc.Close()
	// 逐行透传 + 解析 usage（io.Copy 拿不到 token 用量）
	return copySSEWithUsage(ctx, w, rc, model)
}

// modelAliases 上游已公告下线/改名的模型 → 现役 id。
//
// DeepSeek-V4.1-Flash：模型目录里自带的描述是
//   【2026/11/30 00:00（北京时间）下线】【限时体验】能力更高, 速度更快
// 后继者是 DeepSeek-V4.1-Flash-1017（同一上下文窗口 1M / 输出 64K）。
// 这不是猜测：上游把它写进了 desc 字段，晚于该时刻调用旧 id 必然失败，
// 所以在这里做确定性改写，避免调用方半夜炸掉。
var modelAliases = map[string]string{
	"DeepSeek-V4.1-Flash": "DeepSeek-V4.1-Flash-1017",
}

// resolveModel 把已下线的旧 id 改写成现役 id（大小写精确匹配，其它原样返回）。
func resolveModel(model string) string {
	if v, ok := modelAliases[model]; ok {
		return v
	}
	return model
}

// 上游按账号限制「并发会话数」（实测 3 个），超了直接 400 TM.00001041。
// 网关侧主动降到 2，并在撞上限时短暂等待后重试一次 —— 否则客户端会看到
// 一句毫无上下文的 "并发会话数已达上限"。
var (
	semMu sync.Mutex
	sems  = map[string]chan struct{}{}
)

func acquireSlot(user string) func() {
	semMu.Lock()
	ch, ok := sems[user]
	if !ok {
		ch = make(chan struct{}, 2)
		sems[user] = ch
	}
	semMu.Unlock()
	ch <- struct{}{}
	return func() { <-ch }
}

func isSessionCapErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "TM.00001041")
}

// deriveChatID 给没有 chat_id 的请求派生一个稳定会话 id。
//
// 为什么必须这么做：码道按账号限制「并发会话数」（3 个），而每次不带 chat_id
// 的请求都会在服务端新建一个会话。网关如果原样透传空 id，一个客户端连发几次
// 就会把 3 个名额吃满，之后所有请求都 400 TM.00001041。
//
// 用「会话首条 user 文本」的哈希做 id：同一轮对话的多轮请求得到同一个 id，
// 服务端复用同一会话，不会累积。
func deriveChatID(msgs []ChatMessage) string {
	for _, m := range msgs {
		if m.Role != "user" {
			continue
		}
		raw, err := json.Marshal(m.Content)
		if err != nil {
			break
		}
		sum := sha1.Sum(raw)
		return "agg-" + hex.EncodeToString(sum[:8])
	}
	return "agg-default"
}
