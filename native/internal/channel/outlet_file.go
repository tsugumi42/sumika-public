package channel

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"sumika-native/internal/channel/types"
)

type outletCtxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c outletCtxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func imageExt(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	default:
		return ".img"
	}
}

func (o *Outlet) newSpoolDir() (string, error) {
	if o.cfg.MediaTempDir != "" {
		dir := filepath.Join(o.cfg.MediaTempDir, o.tempInstance, rand.Text())
		return dir, os.MkdirAll(dir, 0o700)
	}
	return os.MkdirTemp("", "sumika-outlet-*")
}

// SweepTemp 清理超过 1 小时的旧实例遗留临时图片目录，跳过当前实例目录且不跟随符号链接。
func (o *Outlet) SweepTemp(now time.Time) error {
	if o.cfg.MediaTempDir == "" {
		return nil
	}
	entries, err := os.ReadDir(o.cfg.MediaTempDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var out error
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 || entry.Name() == o.tempInstance {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			out = errors.Join(out, err)
			continue
		}
		if now.Sub(info.ModTime()) > time.Hour {
			out = errors.Join(out, os.RemoveAll(filepath.Join(o.cfg.MediaTempDir, entry.Name())))
		}
	}
	return out
}

func (o *Outlet) spoolMediaResource(ctx context.Context, orig *types.MediaResource) (*types.MediaResource, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	dir, err := o.newSpoolDir()
	if err != nil {
		return nil, err
	}
	handed := false
	defer func() {
		if !handed {
			_ = os.RemoveAll(dir)
		}
	}()
	path := filepath.Join(dir, "image"+imageExt(orig.MIME))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	err = orig.Read(func(r io.Reader) error {
		_, e := io.Copy(f, outletCtxReader{ctx: ctx, r: r})
		return e
	})
	err = errors.Join(err, f.Close())
	if err != nil {
		return nil, err
	}
	rf, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	res, err := types.FileMedia(orig.ID, orig.MIME, rf, func() error { return os.RemoveAll(dir) })
	if err != nil {
		_ = rf.Close()
		return nil, err
	}
	res.Width, res.Height, res.MD5 = orig.Width, orig.Height, orig.MD5
	handed = true
	return res, nil
}

// spoolLargeImages 在适配器支持 file:/// 图片时，将单张 >= ImageFileSingleBytes（1 MiB）
// 或单段（含合并转发所有节点）合计 >= ImageFilePartBytes（4 MiB）的内存图片/动图落盘为出口托管的 FileMedia，
// 避免经 WS 发送巨型 base64 帧触发 Close 1009 与写锁阻塞；小图保持原内存形态兼容 base64://。
// 调用前已完成 digestImages 与 checkOwned；失败时清理本轮新建临时文件且保留原 resources 交由调用方释放。
func (o *Outlet) spoolLargeImages(ctx context.Context, caps types.MediaCaps, parts []types.Part, resources []*types.MediaResource) ([]*types.MediaResource, error) {
	if !caps.ImageFile {
		return resources, nil
	}
	need := map[*types.MediaResource]bool{}
	var order []*types.MediaResource
	for _, p := range parts {
		var partMemBytes int64
		countMem := func(body []types.BodySegment) {
			for _, s := range body {
				if (s.Kind == types.BodyImage || s.Kind == types.BodyGIF) && s.Media != nil && !s.Media.FileAvailable() {
					partMemBytes += s.Media.Size
				}
			}
		}
		countMem(p.Body)
		for _, n := range p.Nodes {
			countMem(n.Body)
		}
		spoolAll := partMemBytes >= types.ImageFilePartBytes
		markBody := func(body []types.BodySegment) {
			for _, s := range body {
				if (s.Kind == types.BodyImage || s.Kind == types.BodyGIF) && s.Media != nil && !s.Media.FileAvailable() {
					if (spoolAll || s.Media.Size >= types.ImageFileSingleBytes) && !need[s.Media] {
						need[s.Media] = true
						order = append(order, s.Media)
					}
				}
			}
		}
		markBody(p.Body)
		for _, n := range p.Nodes {
			markBody(n.Body)
		}
	}
	if len(order) == 0 {
		return resources, nil
	}
	replaced := make(map[*types.MediaResource]*types.MediaResource, len(order))
	for _, orig := range order {
		res, err := o.spoolMediaResource(ctx, orig)
		if err != nil {
			for _, created := range replaced {
				_ = created.Release()
			}
			return resources, err
		}
		replaced[orig] = res
	}
	rewriteBody := func(body []types.BodySegment) {
		for i := range body {
			if body[i].Media != nil {
				if next, ok := replaced[body[i].Media]; ok {
					body[i].Media = next
				}
			}
		}
	}
	for i := range parts {
		rewriteBody(parts[i].Body)
		for j := range parts[i].Nodes {
			rewriteBody(parts[i].Nodes[j].Body)
		}
	}
	nextResources := make([]*types.MediaResource, 0, len(resources))
	seen := make(map[*types.MediaResource]bool, len(resources))
	for _, r := range resources {
		if next, ok := replaced[r]; ok {
			r = next
		}
		if !seen[r] {
			seen[r] = true
			nextResources = append(nextResources, r)
		}
	}
	for _, orig := range order {
		if err := orig.Release(); err != nil {
			o.logf("出站原内存媒体释放失败：%v", err)
		}
	}
	return nextResources, nil
}
