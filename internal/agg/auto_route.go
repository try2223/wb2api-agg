// auto_route.go 裸模型名的跨平台自动路由。
//
// 规则（用户口径 B：全部自动）：
//   - codearts:x / doubao:x  → 强制指定平台（原逻辑）
//   - cn:x / global:x        → WorkBuddy 的 realm 前缀，仍归默认通道
//   - 裸名 deepseek-v4.1-flash → 自动在 WorkBuddy 与码道之间选：
//       1) 谁真的列了这个模型（不在目录里就不给它）
//       2) 都列了：优先"最早到期的额度"，没有到期信息时按剩余比例
//       3) 都没列：交回 WorkBuddy（它的网关对未知模型名原样转发）
//
// 数据全部来自本进程可直达的上游响应（缓存 60 秒），不额外打外部接口。
package agg

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/misakano7545/workbuddy2api-panel/internal/channel"
	"github.com/misakano7545/workbuddy2api-panel/internal/router"
)

// platformStat 一个平台的额度概况，用于比较到期紧迫度。
type platformStat struct {
	kind     channel.Kind
	remain   float64
	total    float64
	earliest time.Time
	// urgent 表示存在 24 小时内到期的积分（如码道每日签到的 100 分），
	// 这类额度比月度到期更急，排序时顶到最前。
	urgent bool
	// healthy 该平台当前可用（未禁用/未暂停）的账号数。
	// 2026-12-02 事故：生产两个 WorkBuddy 号全被上游吊销，裸名请求仍被路由到
	// workbuddy，结果客户端拿到 503 —— 必须按"有没有活号"做门控。
	healthy int
}

type statsCache struct {
	at    time.Time
	byKnd map[channel.Kind]platformStat
	names map[string]map[channel.Kind]string
	// family 与 names 同构，但键去掉了尾部日期后缀（-1017 这类）。
	// 用途：WorkBuddy 全挂时，裸名 deepseek-v4.1-flash 能落到码道的
	// DeepSeek-V4.1-Flash-1017 上（同一模型的日期快照），而不是直接 503。
	family map[string]map[channel.Kind]string
}

var (
	statsMu    sync.Mutex
	statsEntry *statsCache
)

const statsTTL = 60 * time.Second

func (m *Mux) loadStats(ctx context.Context, r *http.Request) *statsCache {
	statsMu.Lock()
	if statsEntry != nil && time.Since(statsEntry.at) < statsTTL {
		e := statsEntry
		statsMu.Unlock()
		return e
	}
	statsMu.Unlock()

	e := &statsCache{at: time.Now(), byKnd: map[channel.Kind]platformStat{},
		names: map[string]map[channel.Kind]string{}, family: map[string]map[channel.Kind]string{}}

	// 1) 上游 /v1/models（经 Next，避免递归）
	if body := m.captureNext(r, http.MethodGet, "/v1/models"); body != nil {
		var doc struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if json.Unmarshal(body, &doc) == nil {
			for _, it := range doc.Data {
				id := it.ID
				if strings.Contains(id, ":") && !strings.HasPrefix(id, "cn:") && !strings.HasPrefix(id, "global:") {
					continue
				}
				key, matchable := router.Normalize(id)
				if !matchable || key == "" {
					continue
				}
				e.putName(key, channel.KindWorkBuddy, id)
			}
		}
	}

	// 2) 扩展平台目录
	if m.Registry != nil {
		for _, k := range m.Registry.Kinds() {
			if k == channel.KindWorkBuddy {
				continue
			}
			for _, mi := range cachedModels(ctx, m.Registry, k) {
				key, matchable := router.Normalize(mi.ID)
				if !matchable || key == "" {
					continue
				}
				e.putName(key, k, mi.ID)
			}
		}
	}

	// 3) 额度概况：上游 overview（含我们合并进去的扩展平台账号）
	if body := m.captureNext(r, http.MethodGet, "/panel/api/overview"); body != nil {
		var doc struct {
			Accounts []struct {
				UID            string  `json:"uid"`
				Credits        float64 `json:"credits"`
				CreditsTotal   float64 `json:"credits_total"`
				CreditsExpiring float64 `json:"credits_expiring"`
				EarliestExpiry string  `json:"credits_earliest_expiry"`
				Platform       string  `json:"platform"`
				Disabled       bool    `json:"disabled"`
				Paused         bool    `json:"paused"`
			} `json:"accounts"`
		}
		if json.Unmarshal(body, &doc) == nil {
			for _, a := range doc.Accounts {
				k := channel.KindWorkBuddy
				if strings.HasPrefix(a.UID, uidPrefixCodeArts) {
					k = channel.KindCodeArts
				} else if a.Platform != "" {
					k = channel.Kind(a.Platform)
				}
				st := e.byKnd[k]
				st.kind = k
				st.remain += a.Credits
				st.total += a.CreditsTotal
				if !a.Disabled && !a.Paused {
					st.healthy++
				}
				if a.CreditsExpiring > 0 {
					st.urgent = true
				}
				if t, err := time.Parse(time.RFC3339, a.EarliestExpiry); err == nil && !t.IsZero() {
					if st.earliest.IsZero() || t.Before(st.earliest) {
						st.earliest = t
					}
				}
				e.byKnd[k] = st
			}
		}
	}

	statsMu.Lock()
	statsEntry = e
	statsMu.Unlock()
	return e
}

// captureNext 用 Next 处理器跑一次内部请求，返回 200 的响应体，否则 nil。
func (m *Mux) captureNext(r *http.Request, method, path string) []byte {
	req := httptest.NewRequest(method, path, nil)
	for _, h := range []string{"Authorization", "X-Api-Key"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	cw := &captureWriter{header: make(http.Header), code: http.StatusOK}
	m.Next.ServeHTTP(cw, req)
	if cw.code != http.StatusOK {
		return nil
	}
	return cw.body.Bytes()
}

// autoPick 决定裸模型名走哪个平台；kind 为空表示交回 WorkBuddy。
func (m *Mux) autoPick(ctx context.Context, r *http.Request, model string) (channel.Kind, string, bool, bool) {
	key, matchable := router.Normalize(model)
	if !matchable || key == "" {
		return "", "", false, false
	}
	st := m.loadStats(ctx, r)
	owners := st.names[key]
	if len(owners) == 0 {
		// 精确名没有 → 试同一模型的日期快照家族
		// （deepseek-v4.1-flash ↔ deepseek-v4.1-flash-1017）。
		// 场景：WorkBuddy 全挂时，客户端仍写裸名，应该落到码道的 1017 上而不是 503。
		if fam := st.family[key]; len(fam) > 0 {
			owners = fam
		}
	}
	if len(owners) == 0 {
		return "", "", false, false
	}
	// 多个平台都列出这个模型时，失败回退才有意义（回退到另一个真能服务的平台）。
	multi := len(owners) > 1

	type cand struct {
		kind  channel.Kind
		model string
		score float64
	}
	var cands []cand
	for k, id := range owners {
		s := st.byKnd[k]
		c := cand{kind: k, model: id}
		switch {
		case !s.earliest.IsZero():
			days := time.Until(s.earliest).Hours() / 24
			if days < 0 {
				days = 0
			}
			c.score = 200 - days
		case s.urgent:
			c.score = 100 // 只知道"马上要过期"，不知道日期：排在已知日期之后
		case s.total > 0:
			c.score = 50 + 50*(s.remain/s.total)
		default:
			c.score = 10
		}
		if s.total > 0 && s.remain <= 0 {
			c.score = -1
		}
		cands = append(cands, c)
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		return cands[i].kind < cands[j].kind // 同分确定性排序，避免路由抖动
	})

	// 健康门控：平台一个活号都没有时不该被选中。
	// 2026-12-02：两个 WorkBuddy 号被上游吊销后，裸名请求仍被路由到 workbuddy，
	// 客户端拿到 503 no_healthy_account —— 而当时码道是好的。
	anyHealthy := false
	for _, c := range cands {
		if ps, ok := st.byKnd[c.kind]; ok && ps.healthy > 0 {
			anyHealthy = true
			break
		}
	}
	if anyHealthy {
		keep := make([]cand, 0, len(cands))
		for _, c := range cands {
			if ps, ok := st.byKnd[c.kind]; ok && ps.healthy == 0 {
				continue
			}
			keep = append(keep, c)
		}
		cands = keep
	}

	for _, c := range cands {
		if c.score < 0 {
			continue
		}
		// 选中 WorkBuddy 时 kind 返回空（默认通道），但模型 id 一并返回：
		// 客户端写的大小写未必与上游一致，Mux 会用它把 model 改写成标准 id。
		return c.kind, c.model, true, multi
	}
	return "", "", false, false
}

// familyKey 去掉尾部日期快照后缀：deepseek-v4.1-flash-1017 → deepseek-v4.1-flash。
// 只剥 4 位数字（-1017 / -1203 这类），其它后缀一律不动，避免误合并。
func familyKey(key string) string {
	i := strings.LastIndexByte(key, '-')
	if i <= 0 || len(key)-i-1 != 4 {
		return key
	}
	for _, r := range key[i+1:] {
		if r < '0' || r > '9' {
			return key
		}
	}
	return key[:i]
}

// putName 同时写精确索引与家族索引。
func (e *statsCache) putName(key string, k channel.Kind, id string) {
	if e.names[key] == nil {
		e.names[key] = map[channel.Kind]string{}
	}
	e.names[key][k] = id
	fk := familyKey(key)
	if fk == key {
		return
	}
	if e.family[fk] == nil {
		e.family[fk] = map[channel.Kind]string{}
	}
	e.family[fk][k] = id
}
