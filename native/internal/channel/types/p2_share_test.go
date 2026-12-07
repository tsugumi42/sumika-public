package types

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

func TestMemoryMediaShareZeroCopyAndIndependentRelease(t *testing.T) {
	payload := bytes.Repeat([]byte{0x12, 0x34, 0x56, 0x78}, 2<<20) // 8 MiB
	orig := MemoryMedia("orig", "image/png", 1920, 1080, payload)
	orig.MD5 = "0123456789abcdef0123456789abcdef"

	var shared *MediaResource
	allocs := testing.AllocsPerRun(20, func() {
		shared = orig.Share("copy")
	})
	if shared == nil {
		t.Fatal("Share 返回 nil")
	}
	if allocs > 2 {
		t.Fatalf("Share 应只分配极小结构体（零字节拷贝），实际 allocs=%.1f", allocs)
	}
	if unsafe.SliceData(shared.data) != unsafe.SliceData(orig.data) {
		t.Fatal("Share 未共享底层不可变字节切片")
	}
	if shared.ID != "copy" || shared.MIME != orig.MIME || shared.Width != 1920 || shared.Height != 1080 || shared.Size != orig.Size || shared.MD5 != orig.MD5 {
		t.Fatalf("Share 元信息不匹配：%+v", shared)
	}

	// 释放原资源不得影响共享视图
	if err := orig.Release(); err != nil {
		t.Fatal(err)
	}
	if orig.Available() {
		t.Fatal("原资源释放后仍 Available")
	}
	if orig.Share("after-release") != nil {
		t.Fatal("已释放资源不该再产出 Share")
	}
	if !shared.Available() {
		t.Fatal("原资源释放误伤共享视图")
	}
	var got []byte
	if err := shared.Read(func(r io.Reader) error {
		var err error
		got, err = io.ReadAll(r)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("共享视图读出字节不符")
	}

	// 再衍生第二份视图并释放第一份共享视图
	shared2 := shared.Share("copy2")
	if shared2 == nil {
		t.Fatal("共享视图应可继续 Share")
	}
	shared2.MD5 = "fedcba9876543210fedcba9876543210"
	if shared.MD5 == shared2.MD5 {
		t.Fatal("各视图 MD5 应相互独立")
	}
	if err := shared.Release(); err != nil {
		t.Fatal(err)
	}
	if shared.Available() || !shared2.Available() {
		t.Fatal("释放 shared 不应影响 shared2")
	}
	if err := shared2.Release(); err != nil {
		t.Fatal(err)
	}
	if shared2.Available() {
		t.Fatal("shared2 释放后仍 Available")
	}
}

func TestFileMediaShareReturnsNil(t *testing.T) {
	path := filepath.Join(t.TempDir(), "img.png")
	if err := os.WriteFile(path, []byte("file-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := FileMedia("f1", "image/png", f, nil)
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	defer res.Release()
	if res.Share("s1") != nil {
		t.Fatal("FileMedia 不应走内存 Share")
	}
	var nilRes *MediaResource
	if nilRes.Share("s2") != nil {
		t.Fatal("nil MediaResource Share 应返回 nil")
	}
}

func TestPartFileMediaBytesCountsFileImagesEvenWhenImageBase64True(t *testing.T) {
	dir := t.TempDir()
	makeFile := func(name, mime string, size int64) *MediaResource {
		t.Helper()
		p := filepath.Join(dir, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(size); err != nil {
			f.Close()
			t.Fatal(err)
		}
		m, err := FileMedia(name, mime, f, nil)
		if err != nil {
			f.Close()
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = m.Release() })
		return m
	}

	fileImg := makeFile("big.png", "image/png", 4<<20)
	fileGIF := makeFile("anim.gif", "image/gif", 2<<20)
	memImg := MemoryMedia("small", "image/png", 10, 10, make([]byte, 512<<10))

	msgPart := Part{
		Kind: PartMessage,
		Body: []BodySegment{
			{Kind: BodyImage, Media: fileImg},
			{Kind: BodyImage, Media: memImg},
		},
	}
	if gotBytes, vid := PartFileMediaBytes(msgPart, true); gotBytes != 4<<20 || vid {
		t.Fatalf("ImageBase64=true 时已落盘图片也必须计入 PartFileMediaBytes：got=%d vid=%v", gotBytes, vid)
	}
	// PartUploadAllowance：文件图片按真实字节不乘 3/2，内存图片乘 3/2
	wantAllow := UploadAllowance(memImg.Size*3/2 + fileImg.Size)
	if got := PartUploadAllowance(msgPart); got != wantAllow {
		t.Fatalf("PartUploadAllowance=%v, want %v", got, wantAllow)
	}

	fwdPart := Part{
		Kind: PartForward,
		Nodes: []ForwardNode{
			{Name: "A", Body: []BodySegment{{Kind: BodyImage, Media: fileImg}}},
			{Name: "B", Body: []BodySegment{{Kind: BodyGIF, Media: fileGIF}}},
		},
	}
	if gotBytes, vid := PartFileMediaBytes(fwdPart, true); gotBytes != 6<<20 || vid {
		t.Fatalf("合并转发内已落盘图/动图应全部计入 PartFileMediaBytes：got=%d vid=%v", gotBytes, vid)
	}
	if got := PartUploadAllowance(fwdPart); got != UploadAllowance(6<<20) || got <= 10*time.Second {
		t.Fatalf("合并转发文件图片上传放宽量异常：%v", got)
	}
}
