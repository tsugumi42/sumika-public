package linkplugin

import (
	"bytes"
	"io"
	"runtime"
	"testing"

	"sumika-native/internal/channel/types"
)

// 验证 backupParts 与 clonePart 对内存大图走只读共享视图，消除 3× 整图内存拷贝且释放互不干扰。
func TestBackupAndCloneShareMemoryWithoutBulkCopy(t *testing.T) {
	const size = 16 << 20
	payload := bytes.Repeat([]byte{0xab, 0xcd, 0xef, 0x01}, size/4)
	orig := types.MemoryMedia("big", "image/png", 2000, 2000, payload)
	parts := []types.Part{
		{
			Kind: types.PartMessage,
			Body: []types.BodySegment{
				{Kind: types.BodyText, Text: "大图"},
				{Kind: types.BodyImage, Media: orig},
			},
		},
	}

	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)

	backup := backupParts(parts)
	cloned, res, err := clonePart(backup[0])
	if err != nil {
		t.Fatal(err)
	}

	runtime.ReadMemStats(&after)
	allocDelta := after.TotalAlloc - before.TotalAlloc
	// 若走旧的 io.ReadAll 全量拷贝，backup + clonePart 至少分配 32 MiB；共享只读视图应在几 KiB 级别。
	if allocDelta > 1<<20 {
		t.Fatalf("backupParts+clonePart 分配过多（疑似整图拷贝）：TotalAlloc 增量=%d bytes", allocDelta)
	}

	// 释放原图与克隆段，backup 仍完好可读；再释放 backup 也不出错
	if err := orig.Release(); err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if err := r.Release(); err != nil {
			t.Fatal(err)
		}
	}
	if orig.Available() || cloned.Body[1].Media.Available() {
		t.Fatal("已释放的原图或克隆段不应仍可用")
	}
	if !backup[0].Body[1].Media.Available() {
		t.Fatal("原图和补发段释放不应影响备份视图")
	}
	var head [8]byte
	if err := backup[0].Body[1].Media.Read(func(r io.Reader) error {
		_, e := io.ReadFull(r, head[:])
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(head[:], payload[:8]) {
		t.Fatal("备份视图内容被破坏")
	}
}
