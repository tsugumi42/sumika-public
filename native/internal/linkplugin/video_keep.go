package linkplugin

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"sumika-native/internal/channel/types"
	"sumika-native/internal/toolchain"
)

// 视频本地轻量备份（服务合并转发内视频退回 ADR-360/A6 与独立视频方案 A 两级退路）：
// 视频可能达数十～上百 MB，严禁 io.ReadAll 读进内存；发送前在原文件所在的实例临时根目录下建硬链接
// （不占额外磁盘、不拷贝，也不提前打开句柄，免得挡住出口释放原文件）。
// 每次补发/退路从留存硬链接各自生成独立临时目录（硬链接副本或无损换哈希副本）交由出口持有并释放；
// 原留存硬链接一直保留到本次 deliver 结束由 defer release() 统一清理，确保多级退路与清理均不泄漏临时文件。

type keptVideo struct {
	path, dir, mime string
}

type videoKeep struct {
	m map[*types.MediaResource]keptVideo
}

// keepVideos 给所有段（独立消息段与合并转发节点）里的本地文件视频建硬链接；没有就返回空表。
func keepVideos(parts []types.Part) *videoKeep {
	k := &videoKeep{m: map[*types.MediaResource]keptVideo{}}
	keepBody := func(body []types.BodySegment) {
		for _, s := range body {
			if s.Kind != types.BodyVideo || s.Media == nil {
				continue
			}
			if _, exists := k.m[s.Media]; exists {
				continue
			}
			name, err := s.Media.FileName()
			if err != nil {
				continue
			}
			dir := filepath.Join(filepath.Dir(filepath.Dir(name)), "keep-"+rand.Text())
			if os.MkdirAll(dir, 0o700) != nil {
				continue
			}
			path := filepath.Join(dir, filepath.Base(name))
			if os.Link(name, path) != nil {
				_ = os.RemoveAll(dir)
				continue
			}
			k.m[s.Media] = keptVideo{path: path, dir: dir, mime: s.Media.MIME}
		}
	}
	for _, p := range parts {
		keepBody(p.Body)
		for _, n := range p.Nodes {
			keepBody(n.Body)
		}
	}
	return k
}

// has 说这个视频资源有没有留存的本地硬链接备份。
func (k *videoKeep) has(m *types.MediaResource) bool {
	if k == nil || m == nil {
		return false
	}
	_, ok := k.m[m]
	return ok
}

// reopenMedia 从留存硬链接另建一个独立临时目录里的硬链接并打开成新 FileMedia（出口发完删这个副本目录，不动原留存）。
func (k *videoKeep) reopenMedia(m *types.MediaResource) (*types.MediaResource, bool) {
	if k == nil || m == nil {
		return nil, false
	}
	v, ok := k.m[m]
	if !ok {
		return nil, false
	}
	dir := filepath.Join(filepath.Dir(v.dir), "retry-"+rand.Text())
	if os.MkdirAll(dir, 0o700) != nil {
		return nil, false
	}
	path := filepath.Join(dir, filepath.Base(v.path))
	if os.Link(v.path, path) != nil {
		_ = os.RemoveAll(dir)
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, false
	}
	res, err := types.FileMedia(rand.Text(), v.mime, f, func() error { return os.RemoveAll(dir) })
	if err != nil {
		f.Close()
		_ = os.RemoveAll(dir)
		return nil, false
	}
	return res, true
}

// reopen 用留下的硬链接造一段只有这个视频的消息和它的资源（资源交给出口，发完连副本目录一起删）；没留下返回 false。
func (k *videoKeep) reopen(seg types.BodySegment) (types.Part, []*types.MediaResource, bool) {
	res, ok := k.reopenMedia(seg.Media)
	if !ok {
		return types.Part{}, nil, false
	}
	return types.Part{Kind: types.PartMessage, Body: []types.BodySegment{{Kind: types.BodyVideo, Media: res}}}, []*types.MediaResource{res}, true
}

// rehashMedia 生成一个完全可播但文件 MD5 不同的极速无损副本（方案 A 第 1 级，零重编码、不读进内存）：
// 优先流式拷贝并在标准 MP4 尾部追加合规的 16 字节 free box；若非标准 MP4 容器或末 box 为 size=0，
// 回退 ffmpeg -c copy -movflags +faststart -metadata comment=<unique>。
func (k *videoKeep) rehashMedia(ctx context.Context, m *types.MediaResource) (*types.MediaResource, error) {
	if k == nil || m == nil {
		return nil, errNoBackup
	}
	v, ok := k.m[m]
	if !ok {
		return nil, errNoBackup
	}
	dir := filepath.Join(filepath.Dir(v.dir), "rehash-"+rand.Text())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	dst := filepath.Join(dir, filepath.Base(v.path))
	if err := rehashMP4File(ctx, v.path, dst); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	f, err := os.Open(dst)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	res, err := types.FileMedia(rand.Text(), v.mime, f, func() error { return os.RemoveAll(dir) })
	if err != nil {
		f.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}
	return res, nil
}

// release 删掉本次展开留存的全部硬链接目录。
func (k *videoKeep) release() {
	if k == nil {
		return
	}
	for m, v := range k.m {
		_ = os.RemoveAll(v.dir)
		delete(k.m, m)
	}
}

// rehashMP4File 为本地 MP4 生成内容等价但文件 MD5 不同的无损副本。
func rehashMP4File(ctx context.Context, srcPath, dstPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	st, err := src.Stat()
	if err != nil {
		src.Close()
		return err
	}
	canAppend := st.Mode().IsRegular() && validISOBMFFForAppend(src, st.Size())
	if canAppend {
		err = copyWithMP4FreeBox(src, dstPath)
		closeErr := src.Close()
		if err != nil {
			_ = os.Remove(dstPath)
			return err
		}
		return closeErr
	}
	src.Close()
	return remuxMP4WithUniqueComment(ctx, srcPath, dstPath)
}

// validISOBMFFForAppend 仅靠 ReadAt 扫描顶层 ISOBMFF box（不把视频读进内存）：
// 首 box 必须是 ftyp、所有 box 边界严格吻合文件总长、无 size==0（延伸至 EOF）的末 box、且包含 moov 与 mdat。
func validISOBMFFForAppend(f *os.File, size int64) bool {
	if size < 24 {
		return false
	}
	var hdr [16]byte
	var off int64
	boxes := 0
	hasMoov, hasMdat := false, false
	for off < size {
		if size-off < 8 {
			return false
		}
		if _, err := f.ReadAt(hdr[:8], off); err != nil {
			return false
		}
		boxSize := int64(binary.BigEndian.Uint32(hdr[0:4]))
		boxType := hdr[4:8]
		for _, c := range boxType {
			if c < 0x20 || c > 0x7e {
				return false
			}
		}
		if boxes == 0 && string(boxType) != "ftyp" {
			return false
		}
		switch boxSize {
		case 0:
			// size==0 表示此 box 延续至 EOF，尾部直接追加 free box 会破坏该 box 语义，须走 ffmpeg remux
			return false
		case 1:
			if size-off < 16 {
				return false
			}
			if _, err := f.ReadAt(hdr[8:16], off+8); err != nil {
				return false
			}
			ext := binary.BigEndian.Uint64(hdr[8:16])
			if ext < 16 || ext > uint64(size-off) {
				return false
			}
			boxSize = int64(ext)
		default:
			if boxSize < 8 || boxSize > size-off {
				return false
			}
			if boxes == 0 && boxSize < 12 {
				return false
			}
		}
		switch string(boxType) {
		case "moov":
			hasMoov = true
		case "mdat":
			hasMdat = true
		}
		off += boxSize
		boxes++
		if boxes > 1024 {
			return false
		}
	}
	return off == size && boxes >= 2 && hasMoov && hasMdat
}

// copyWithMP4FreeBox 流式复制 MP4 并在尾部追加一个 16 字节合规 ISOBMFF free box（8 字节随机负载），改变文件 MD5 且不重编码。
func copyWithMP4FreeBox(src *os.File, dstPath string) error {
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	var freeBox [16]byte
	binary.BigEndian.PutUint32(freeBox[0:4], 16)
	copy(freeBox[4:8], "free")
	if _, err := rand.Read(freeBox[8:16]); err != nil {
		dst.Close()
		return err
	}
	if _, err := dst.Write(freeBox[:]); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

// remuxMP4WithUniqueComment 是非标准 MP4 容器的零重编码回退：用 ffmpeg -c copy -movflags +faststart 写入唯一 comment 元数据。
func remuxMP4WithUniqueComment(ctx context.Context, srcPath, dstPath string) error {
	tool, ok := toolchain.Lookup("ffmpeg")
	if !ok {
		return errors.New("没找到 ffmpeg")
	}
	cmd := exec.CommandContext(ctx, tool.Path,
		"-v", "error", "-nostdin", "-threads", "1", "-y",
		"-protocol_whitelist", "file,pipe", "-enable_drefs", "0", "-use_absolute_path", "0",
		"-i", srcPath,
		"-c", "copy", "-movflags", "+faststart",
		"-metadata", "comment=rehash-"+rand.Text(),
		dstPath,
	)
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("视频换哈希 remux 失败")
	}
	st, err := os.Stat(dstPath)
	if err != nil || st.Size() <= 0 {
		return errors.New("视频换哈希输出无效")
	}
	return nil
}
