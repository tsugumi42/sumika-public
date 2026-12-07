// Package tools 定义内置工具契约（Declaration、Result、MemoryDecls、CallTarget）与桌面基础工具（clipboard、open、notify）。
package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"sumika-native/internal/jsjson"
	"sumika-native/internal/jsstr"
	"sumika-native/internal/kernel"
	"sumika-native/internal/llm/media"
	"sumika-native/internal/store"
)

// Declaration 是一个工具给模型看的样子。
type Declaration struct {
	Name, Description string
	// Parameters 是参数的 JSON Schema。
	Parameters string
	// ConstrainedSampling 是工具的可选严格模式声明（不进请求，仅参与估算）。
	ConstrainedSampling string
}

// ResultDisposition 归结果宿主持有；执行返回与上下文取消都不是接纳事实。
type ResultDisposition interface {
	Accept()
	Discard()
}

// Result 是一次工具调用的结果：Text 给模型看，Details 给界面看并存进 steps，IsError 是执行时抛了错。
type Result struct {
	Text           string
	IsError        bool
	Details        any
	FullResult     *kernel.ResultRef `json:"-"`
	Partial        bool              `json:"-"`
	Controlled     bool              `json:"-"`
	ControlledText string            `json:"-"`
	OnAccepted     func()            `json:"-"`
	Acceptable     func() bool       `json:"-"`
	Images         []media.Image     `json:"-"`
	Disposition    ResultDisposition `json:"-"`
}

// OwnerConsole 是主人 × 本地主窗口能用的内置桌面工具（clipboard / open / notify）。
func OwnerConsole() []Declaration {
	return append([]Declaration(nil), desktopDecls...)
}

// MemoryDecls 是记忆插件的正式声明出口。
func MemoryDecls() []Declaration {
	return []Declaration{
		{
			Name:        "memory_search",
			Description: "在你自己的记忆里查找相关的事实、约定和过去对话的要点。每轮已经自动带上了最相关的几条，只有需要更多时才用。事实前面的编号（#开头）在发现记错了、要用 remember 改的时候用。",
			Parameters:  `{"type":"object","required":["query"],"properties":{"query":{"type":"string","description":"要找什么，用自然语言写"}}}`,
		},
		{
			Name:        "recall_raw",
			Description: "在你看到过的原始聊天记录里找原话。记忆里只有大意、需要确认对方当时具体怎么说的时候用。",
			Parameters:  `{"type":"object","required":["keywords"],"properties":{"keywords":{"type":"string","description":"原话里可能出现的词，用空格分开"}}}`,
		},
		{
			Name:        "remember",
			Description: rememberDescription + " 所有者自身事实和偏好可供所有角色想起；你和所有者的关系、称呼、约定、边界、共同经历、只告诉你的事，only_her 写 true；只有所有者自身事实写 false，拿不准写 true。",
			Parameters:  rememberParameters,
		},
		forgetDecl,
	}
}

var forgetDecl = Declaration{Name: "memory_forget", Description: forgetDescription, Parameters: forgetParameters}

const forgetDescription = "忘掉一条记忆：以后不再想起它，也不会被后台整理或 remember 复活；库里没有真删，留着记录。只在所有者明确说这条不对、过时了或者不要再记的时候用：先用 memory_search 查到那条的编号（# 开头的 6 位），id 填它，reason 一句话写为什么，source_quote 引用所有者要你忘掉的那句原话。只能忘掉关于所有者或你自己的记忆，受所有者确认或历史导入保护的、片段、已经忘掉的、编号不存在的都会报错。只是改错用 remember 的 replaces，不用忘掉。工具成功才说忘掉了。"

const forgetParameters = `{"type":"object","required":["id","reason","source_quote"],"properties":{"id":{"type":"string","description":"memory_search 里那条的六位编号，# 可有可无"},"reason":{"type":"string","description":"为什么要忘掉，一句话"},"source_quote":{"type":"string","description":"本轮已经看到的所有者输入中要求忘掉它的完整连续原文；不能引用尚未看到的新消息"}}}`

const rememberDescription = "保存以后确实用得上的稳定偏好、明确边界或近期约定。先判断价值，再核来源：普通闲聊、重复晚安或表白、缺对象的评论不用逐条记；后台会自动整理，但也允许不保存。先搜索已有记忆，重复不新增。source_quote 引用所有者原话；你自己的现实经历不能凭空存成事实。工具写入是 AI 提炼，不等于所有者确认，不能自行覆盖受保护或撤销的记忆。临时安排填写期限，到期不代表已完成。工具成功才说记住了。"

const rememberParameters = `{"type":"object","required":["kind","text","temporal","source_quote"],"properties":{"kind":{"type":"string","enum":["fact","promise","preference","boundary"]},"text":{"type":"string","description":"第三人称一句话，带时间"},"subject":{"type":"string","description":"所有者写 owner，你自己写 self"},"only_her":{"type":"boolean","description":"关系、约定、共同经历或只告诉你的事写 true；只有所有者自身事实或偏好写 false；拿不准写 true"},"replaces":{"type":"string","description":"memory_search 的六位编号；不是改错就省略"},"temporal":{"type":"string","enum":["stable","temporary"],"description":"稳定偏好或事实用 stable；近期状态、一次安排用 temporary"},"valid_until":{"type":"string","description":"仅 temporary：明确的未来截止时刻，RFC3339 含时区；未知则省略，七天后停止现状召回，不表示完成"},"source_quote":{"type":"string","description":"本轮已经看到的所有者输入中支持本条的完整连续原文；歧义时引用更完整，不能引用尚未看到的新消息"}}}`

// Builtin 说 name 是不是内置的桌面工具（OwnerConsole 里的）。
func Builtin(name string) bool { return builtin[name] }

var builtin = func() map[string]bool {
	m := map[string]bool{}
	for _, d := range OwnerConsole() {
		m[d.Name] = true
	}
	return m
}()

// Prepare 返回规范化后的参数；内置桌面工具不需要改写参数。
func Prepare(_ string, args jsjson.Value) jsjson.Value { return args }

// Execute 跑一个内置桌面工具（clipboard / open / notify）。
func Execute(ctx context.Context, cwd, name string, args jsjson.Value) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{Text: "Operation aborted", IsError: true}, nil
	}
	var text string
	var err error
	switch name {
	case "clipboard":
		text, err = clipboardTool(args)
	case "open":
		text, err = openTool(cwd, args)
	case "notify":
		text, err = notifyTool(ctx, args)
	default:
		return Result{}, fmt.Errorf("没有内置工具 %s", name)
	}
	if err != nil {
		return Result{Text: err.Error(), IsError: true}, nil
	}
	return Result{Text: text}, nil
}

func lit(s string) string {
	j, _ := store.JSString(s)
	return j
}

func join(ds []Declaration, one func(Declaration) string) string {
	parts := make([]string, len(ds))
	for i, d := range ds {
		parts[i] = one(d)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// Item 是一个工具给 Sumika 估算用的那份：{"name","description","parameters"}。
func Item(d Declaration) string {
	return `{"name":` + lit(d.Name) + `,"description":` + lit(d.Description) + `,"parameters":` + d.Parameters + `}`
}

// FixedJSON 是算固定前缀时的那份工具声明 JSON。
func FixedJSON(ds []Declaration) string { return join(ds, Item) }

// PiJSON 是估输出上限时的那份工具声明 JSON（有 constrainedSampling 才带）。
func PiJSON(ds []Declaration) string {
	return join(ds, func(d Declaration) string {
		s := `{"name":` + lit(d.Name) + `,"description":` + lit(d.Description) + `,"parameters":` + d.Parameters
		if d.ConstrainedSampling != "" {
			s += `,"constrainedSampling":` + d.ConstrainedSampling
		}
		return s + "}"
	})
}

func argString(args jsjson.Value, key string) (string, bool) {
	v, ok := args.Obj[key]
	if !ok || v.Kind != jsjson.String {
		return "", false
	}
	return v.Str, true
}

var unicodeSpaces = regexp.MustCompile("[\u00A0\u2000-\u200A\u202F\u205F\u3000]")
var winShellPath = regexp.MustCompile(`(?i)^/(?:mnt/|cygdrive/)?([a-z])(?:/(.*))?$`)

func normalizeWindowsShellPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.Contains(p, `\`) {
		return p
	}
	m := winShellPath.FindStringSubmatch(p)
	if m == nil {
		return p
	}
	return strings.ToUpper(m[1]) + `:\` + strings.ReplaceAll(m[2], "/", `\`)
}

func normalizePath(p string, toolInput bool) string {
	if toolInput {
		p = unicodeSpaces.ReplaceAllString(p, " ")
		p = strings.TrimPrefix(p, "@")
	}
	p = normalizeWindowsShellPath(p)
	if home, err := os.UserHomeDir(); err == nil {
		if p == "~" {
			return home
		}
		if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
			return filepath.Join(home, p[2:])
		}
	}
	if strings.HasPrefix(p, "file://") {
		if fp, err := jsstr.FileURLToPath(p); err == nil {
			return fp
		}
	}
	return p
}

func resolveToCwd(p, cwd string) string {
	n := normalizePath(p, true)
	if filepath.IsAbs(n) {
		return filepath.Clean(n)
	}
	if cwd == "" {
		return filepath.Clean(n)
	}
	return filepath.Clean(filepath.Join(normalizePath(cwd, false), n))
}
