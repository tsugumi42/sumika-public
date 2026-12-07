package turn

import (
	"context"
	"database/sql"
	"encoding/json"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"sumika-native/internal/approval"
	"sumika-native/internal/config"
	"sumika-native/internal/jsjson"
	"sumika-native/internal/llm/llmtest"
	"sumika-native/internal/store"
)

type testCase struct {
	Now         string            `json:"now"`
	CharacterID string            `json:"characterId"`
	Files       map[string]string `json:"files"`
	Characters  map[string]struct {
		Model string `json:"model"`
	} `json:"characters"`
	Models    []json.RawMessage `json:"models"`
	Text      string            `json:"text"`
	Reply     llmtest.Reply     `json:"reply"`
	Replies   []llmtest.Reply   `json:"replies"`
	Interject []struct {
		On      string `json:"on"`
		Request int    `json:"request"`
		N       int    `json:"n"`
		Do      string `json:"do"`
	} `json:"interject"`
}

const defaultHarnessCaseJSON = `{
  "now": "2026-10-25T00:05:00+08:00",
  "characterId": "suzu",
  "files": {
    "characters/suzu/card/character.yml": "name: 铃\nownerName: 主人\n",
    "characters/suzu/card/character.md": "<!-- 测试用的卡，名字是编的 -->\n## 身份\n铃，住在主人电脑里的女仆。\n\n## 行为\n干活利落，话说到点上。\n\n## 表达\n短句，像发消息。\n\n## 私下\n喜欢被夸。\n",
    "config/prompts/scene-home.md": "现在的场合：本地主窗口里的私聊（测试场景：不写工作目录，工作目录每次跑都不一样）。"
  },
  "characters": {"suzu": {"model": "test/think"}},
  "models": [{
    "id": "test/think",
    "context_length": 1048000,
    "max_output_tokens": 32000,
    "reasoning": true,
    "supported_reasoning_levels": [{"effort": "low"}, {"effort": "medium"}, {"effort": "high"}]
  }],
  "text": "再看看",
  "reply": {
    "reasoning": ["主人叫我，", "回一句。"],
    "content": ["在呢在呢，", "怎么啦～】【"],
    "usage": {"prompt_tokens": 1200, "completion_tokens": 30, "prompt_tokens_details": {"cached_tokens": 1024}, "completion_tokens_details": {"reasoning_tokens": 12}},
    "headers": {"x-magpie-provider": "fake-provider", "x-magpie-model": "fake/think-1"}
  },
  "replies": [
    {
      "reasoning": ["主人叫我，", "答应一声。"],
      "content": ["在呢。"],
      "usage": {"prompt_tokens": 1500, "completion_tokens": 20, "prompt_tokens_details": {"cached_tokens": 1024}, "completion_tokens_details": {"reasoning_tokens": 0}},
      "headers": {"x-magpie-provider": "fake-provider", "x-magpie-model": "fake/think-1"}
    },
    {
      "reasoning": [],
      "content": ["好呀。"],
      "usage": {"prompt_tokens": 1600, "completion_tokens": 20, "prompt_tokens_details": {"cached_tokens": 1024}, "completion_tokens_details": {"reasoning_tokens": 0}},
      "headers": {"x-magpie-provider": "fake-provider", "x-magpie-model": "fake/think-1"}
    }
  ]
}`

func defaultTestCase(t *testing.T) testCase {
	t.Helper()
	var c testCase
	if err := json.Unmarshal([]byte(defaultHarnessCaseJSON), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

var (
	factoryOnce sync.Once
	factoryDir  string
	factoryErr  error
)

func factoryRoot(t *testing.T) string {
	t.Helper()
	factoryOnce.Do(func() {
		repo, err := config.FindRoot(".")
		if err != nil {
			factoryErr = err
			return
		}
		dir, err := os.MkdirTemp("", "turn-factory-")
		if err != nil {
			factoryErr = err
			return
		}
		os.MkdirAll(filepath.Join(dir, "prompts"), 0o755)
		entries, _ := os.ReadDir(filepath.Join(repo, "prompts"))
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".md") {
				b, _ := os.ReadFile(filepath.Join(repo, "prompts", e.Name()))
				os.WriteFile(filepath.Join(dir, "prompts", e.Name()), b, 0o644)
			}
		}
		factoryDir = dir
	})
	if factoryErr != nil {
		t.Fatal(factoryErr)
	}
	return factoryDir
}

func gateway(t *testing.T, c testCase, bodies *[]string, bodiesMu *sync.Mutex) *httptest.Server {
	return memServer(gatewayHandler(t, c, bodies, bodiesMu))
}

func gatewayHandler(t *testing.T, c testCase, bodies *[]string, bodiesMu *sync.Mutex) http.HandlerFunc {
	return llmtest.Handler(llmtest.Script{Models: c.Models, Reply: c.Reply, Replies: c.Replies, Hold: func(nth int) int {
		hold := -1
		for _, x := range c.Interject {
			if x.On == "delta" && x.Do != "steer" && x.Request == nth {
				hold = x.N
			}
		}
		return hold
	}}, bodies, bodiesMu)
}

func (h *harness) bodyCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.bodies)
}

func sameLengthTempDir(t *testing.T) string {
	t.Helper()
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	for range 100 {
		name := make([]byte, 6)
		for i := range name {
			name[i] = letters[rand.IntN(len(letters))]
		}
		dir := filepath.Join(os.TempDir(), "sumika-golden-wd-"+string(name))
		if err := os.Mkdir(dir, 0o755); err == nil {
			t.Cleanup(func() { os.RemoveAll(dir) })
			return dir
		}
	}
	t.Fatal("建不了临时的工作目录")
	return ""
}

func rows(t *testing.T, db *sql.DB, q string, args ...any) []map[string]any {
	t.Helper()
	rs, err := db.Query(q, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rs.Close()
	cols, _ := rs.Columns()
	out := []map[string]any{}
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		m := map[string]any{}
		for i, c := range cols {
			switch v := vals[i].(type) {
			case int64:
				m[c] = float64(v)
			case []byte:
				m[c] = string(v)
			default:
				m[c] = v
			}
		}
		out = append(out, m)
	}
	return out
}

// testToolGate 在单测里模拟桌面确认卡：mode=="yolo" 时全部放行；否则 open 与写入剪贴板发确认卡。
type testToolGate struct {
	approvals *approval.Approvals
	mode      string
}

func (g *testToolGate) Allow(ctx context.Context, call ToolCall) string {
	if g == nil || g.mode == "yolo" {
		return ""
	}
	if !needsDesktopConfirm(call.Name, call.Args) {
		return ""
	}
	if !ownerConsoleAudience(call.Audience) {
		return "当前场合不能执行这个本机操作。"
	}
	d := g.approvals.Ask(ctx, approval.Request{
		CharacterID:  call.CharacterID,
		Conversation: call.Conversation,
		ToolCallID:   call.Identity.ToolID,
		Identity:     call.Identity,
		Tool:         call.Name,
		Title:        "确认执行 " + call.Name,
		Options:      []string{"once", "deny"},
	})
	if d.Kind == "approved" {
		return ""
	}
	if d.Reason != "" {
		return "主人拒绝了：" + d.Reason
	}
	return "未获得主人确认。"
}

func wireTestApprovalSteps(a *approval.Approvals, st *store.Store) {
	a.Persist = func(req approval.Request, d *approval.Decision) error {
		if req.Identity.ToolID != "" {
			req.ToolCallID = req.Identity.ToolID
		}
		if req.Identity.RunID != "" {
			if err := st.RecordStepIdentity(req.ToolCallID, req.Identity, -1); err != nil {
				return err
			}
		}
		if d == nil {
			_, err := st.Trace.Exec(`INSERT INTO steps (id, character_id, kind, status, approval_json)
				VALUES (?1, ?2, 'tool', 'waiting', ?3)
				ON CONFLICT(id) DO UPDATE SET status = 'waiting', approval_json = ?3
				WHERE steps.ended_at IS NULL AND json_extract(steps.approval_json, '$.decision') IS NULL`,
				req.ToolCallID, req.CharacterID, `{"title":`+jsjson.Quote(req.Title)+`}`)
			return err
		}
		status := d.Kind
		if status == "approved" {
			status = "running"
		}
		_, err := st.Trace.Exec(`INSERT INTO steps (id, character_id, kind, status, approval_json)
			VALUES (?1, ?2, 'tool', ?3, ?4)
			ON CONFLICT(id) DO UPDATE SET approval_json = ?4,
			status = CASE WHEN ?3 = 'running' AND steps.ended_at IS NOT NULL THEN steps.status ELSE ?3 END`,
			req.ToolCallID, req.CharacterID, status, `{"title":`+jsjson.Quote(req.Title)+`,"decision":`+jsjson.Quote(d.Kind)+`}`)
		return err
	}
}
