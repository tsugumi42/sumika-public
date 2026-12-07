package linkplugin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"sync"
	"time"

	"sumika-native/internal/channel/types"
)

// 出口发完一个计划就释放计划里的媒体，所以换形式重发要用事先留好的备份：静态图、动图的字节拷一份留在内存里
// （图片有上限，见 linkexpand.imageLimit）；视频是文件、可能上百 MB，严禁拷进内存，改由 videoKeep 留本地硬链接备份（video_keep.go）。

// cloneLimit 是备份单个媒体的上限；比它大的不备份（那一段被拒后只能退文字，写明原因）
const cloneLimit = 32 << 20

// errNoBackup：这段的媒体没有备份（视频、超大、已释放）
var errNoBackup = errors.New("媒体没有备份")

func cloneMedia(m *types.MediaResource) *types.MediaResource {
	if m == nil || !m.Available() || m.Size > cloneLimit {
		return nil
	}
	if shared := m.Share(rand.Text()); shared != nil {
		return shared
	}
	var raw []byte
	if err := m.Read(func(r io.Reader) error {
		var e error
		raw, e = io.ReadAll(io.LimitReader(r, cloneLimit+1))
		return e
	}); err != nil || len(raw) == 0 || len(raw) > cloneLimit {
		return nil
	}
	return types.MemoryMedia(rand.Text(), m.MIME, m.Width, m.Height, raw)
}

// backupBody 拷一份正文：图和动图的媒体拷成独立的内存资源，视频不拷进内存（保留原指针键以在 videoKeep 中索引本地硬链接）
func backupBody(body []types.BodySegment) []types.BodySegment {
	if body == nil {
		return nil
	}
	out := make([]types.BodySegment, len(body))
	for i, s := range body {
		out[i] = s
		switch s.Kind {
		case types.BodyImage, types.BodyGIF:
			out[i].Media = cloneMedia(s.Media)
		case types.BodyText:
		case types.BodyVideo:
			// 视频不拷进内存：留着原资源指针作键，退路或转发退回时按它从 videoKeep 取本地硬链接
		default:
			out[i].Media = nil
		}
	}
	return out
}

// backupParts 在发出去之前给每一段留一份备份。没有媒体的段几乎不花东西
func backupParts(parts []types.Part) []types.Part {
	out := make([]types.Part, len(parts))
	for i, p := range parts {
		out[i] = p
		out[i].Body = backupBody(p.Body)
		if p.Nodes != nil {
			out[i].Nodes = make([]types.ForwardNode, len(p.Nodes))
			for j, n := range p.Nodes {
				n.Body = backupBody(n.Body) // 节点的别的字段（显示名、引用的节点）原样带上
				out[i].Nodes[j] = n
			}
		}
	}
	return out
}

// clonePart 从备份造一份能发的段：媒体再拷一份新资源（出口发完会释放它），返回这些资源交给出口。
// 有媒体段没备份就返回 errNoBackup。
func clonePart(p types.Part) (types.Part, []*types.MediaResource, error) {
	var res []*types.MediaResource
	var failed bool
	body := func(in []types.BodySegment) []types.BodySegment {
		if in == nil {
			return nil
		}
		out := make([]types.BodySegment, len(in))
		for i, s := range in {
			out[i] = s
			if s.Kind == types.BodyText {
				continue
			}
			if s.Kind == types.BodyVideo {
				failed = true // 视频没有备份（备份里的原资源可能还没释放，也不能拷进内存发）
				continue
			}
			c := cloneMedia(s.Media)
			if c == nil {
				failed = true
				continue
			}
			out[i].Media = c
			res = append(res, c)
		}
		return out
	}
	cp := p
	cp.Body = body(p.Body)
	if p.Nodes != nil {
		cp.Nodes = make([]types.ForwardNode, len(p.Nodes))
		for i, n := range p.Nodes {
			n.Body = body(n.Body)
			cp.Nodes[i] = n
		}
	}
	if failed {
		return types.Part{}, nil, errNoBackup
	}
	return cp, res, nil
}

// mediaSegs 列一段里的媒体段（正文和各节点），按出现顺序
func mediaSegs(p types.Part) []types.BodySegment {
	var out []types.BodySegment
	for _, s := range p.Body {
		if s.Kind != types.BodyText {
			out = append(out, s)
		}
	}
	for _, n := range p.Nodes {
		for _, s := range n.Body {
			if s.Kind != types.BodyText {
				out = append(out, s)
			}
		}
	}
	return out
}

// partKey 是这一段里所有媒体内容的哈希（不含文字）：同一张图再来，认得出它。没有媒体或没有备份返回空
func partKey(p types.Part) string {
	h := sha256.New()
	n := 0
	for _, s := range mediaSegs(p) {
		if s.Media == nil || s.Kind == types.BodyVideo {
			return "" // 视频不转图，也不按图记结论
		}
		if err := s.Media.Read(func(r io.Reader) error { _, e := io.Copy(h, r); return e }); err != nil {
			return ""
		}
		n++
	}
	if n == 0 {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// ---- 按图记的结论 ----

// 换形式的阶梯（按顺序试）
type form int

const (
	formDirect       form = iota // 正常发：消息里直接带图
	formForward                  // 原本就是合并转发的段，原样发（阶梯里只作为这类段的第一级）
	formTurned                   // 合并转发，里面的静态图转 180°
	formRotated                  // 直接发，静态图转 180°
	formVideoRehash              // 视频：无损换哈希直接重发（方案 A 第 1 级）
	formVideoForward             // 视频：包进单节点合并转发试一次（方案 A 第 2 级）
	formCount
)

func (f form) String() string {
	switch f {
	case formForward, formVideoForward:
		return "合并转发"
	case formTurned:
		return "转 180° 的合并转发"
	case formRotated:
		return "转 180° 直接发"
	case formVideoRehash:
		return "换哈希直接重发"
	}
	return "直接发"
}

// rank 是形式在阶梯上的高低：0 原样、1 直接发转图、2 合并转发转图。imageMode 从哪一级开始按它比。
func (f form) rank() int {
	switch f {
	case formRotated:
		return 1
	case formTurned:
		return 2
	}
	return 0
}

const (
	verdictTTL = 6 * time.Hour
	verdictMax = 512
)

// verdictBook 记“这张图在这个场合哪种形式被协议端明确拒收过、哪种发成过”。只在内存里，到期自动忘；
// 键是场合加图片内容的哈希：一张图被拒，只影响这张图，不影响整个群的图片（能力缺失才按场合降级，见 app/media_block.go）。
// 用途：同一张图再来时跳过已知被拒的形式、先试发成过的那种，少往 QQ 提交注定被拒的内容。
//
// 另记一档“没等到确认”（quiet）：发出去了，没回包确认、也等不到回声，多半是 QQ 把这张图吞了，但协议端没拒过。
// 它只决定起步（原样发没等到确认过的，下次直接从换形式起步，省一次多半白发、还要干等的提交），不让阶梯跳过任何一级：
// 混成“被拒”时，原样和转 180° 两级都没等到确认，同一张图第二次就一级都不试、直接退文字版（2026-12-03 23:58 日志）。
type verdictBook struct {
	mu sync.Mutex
	m  map[string]*verdict
}

type verdict struct {
	bad [formCount]bool
	// quietUntil 是各形式“没等到确认”（不是被拒）的期限：只影响起步，不跳级。按形式各自计时，不跟 until 走：
	// until 每记一次结论就续 6 小时（转图成功也算），共用的话原样那一档会被别的级一直续着，同一张图常发就永远不再原样试（复核问题 4）
	quietUntil [formCount]time.Time
	good       int // -1 没有
	until      time.Time
}

func (b *verdictBook) empty() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.m) == 0
}

func (b *verdictBook) get(key string, now time.Time) (bad, quiet [formCount]bool, good int) {
	if key == "" {
		return bad, quiet, -1
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	v, ok := b.m[key]
	if !ok || !now.Before(v.until) {
		delete(b.m, key)
		return bad, quiet, -1
	}
	for f := range quiet {
		quiet[f] = now.Before(v.quietUntil[f])
	}
	return v.bad, quiet, v.good
}

// mark 记一次结论：ok 为真是这种形式发成了，否则是被明确拒收
func (b *verdictBook) mark(key string, f form, ok bool, now time.Time) {
	b.record(key, f, now, func(v *verdict) {
		if ok {
			v.good = int(f)
			v.bad[f], v.quietUntil[f] = false, time.Time{}
			return
		}
		v.bad[f] = true
		if v.good == int(f) {
			v.good = -1
		}
	})
}

// markQuiet 记“这种形式发出去了却没等到确认”：不算被拒（见 verdictBook 的说明）
func (b *verdictBook) markQuiet(key string, f form, now time.Time) {
	b.record(key, f, now, func(v *verdict) {
		v.quietUntil[f] = now.Add(verdictTTL)
		if v.good == int(f) {
			v.good = -1
		}
	})
}

func (b *verdictBook) record(key string, f form, now time.Time, set func(*verdict)) {
	if key == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.m == nil {
		b.m = map[string]*verdict{}
	}
	if _, exists := b.m[key]; !exists && len(b.m) >= verdictMax {
		var oldest string
		for k, v := range b.m {
			if oldest == "" || v.until.Before(b.m[oldest].until) {
				oldest = k
			}
		}
		delete(b.m, oldest)
	}
	v := b.m[key]
	if v == nil || !now.Before(v.until) {
		v = &verdict{good: -1}
		b.m[key] = v
	}
	v.until = now.Add(verdictTTL)
	set(v)
}
