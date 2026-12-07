package fetch

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type zipEntry struct {
	name string
	body []byte
	mode fs.FileMode
}

func makeZip(t *testing.T, entries []zipEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		h.SetMode(mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatalf("CreateHeader(%q): %v", e.name, err)
		}
		if len(e.body) > 0 {
			if _, err := w.Write(e.body); err != nil {
				t.Fatalf("Write(%q): %v", e.name, err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

type tarEntry struct {
	name     string
	body     []byte
	mode     int64
	typeflag byte
	linkname string
}

func makeTarGz(t *testing.T, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		tf := e.typeflag
		if tf == 0 {
			tf = tar.TypeReg
		}
		mode := e.mode
		if mode == 0 {
			if tf == tar.TypeDir {
				mode = 0o755
			} else {
				mode = 0o644
			}
		}
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     mode,
			Size:     int64(len(e.body)),
			Typeflag: tf,
			Linkname: e.linkname,
		}
		if tf != tar.TypeReg && tf != tar.TypeRegA {
			hdr.Size = 0
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatalf("WriteHeader(%q): %v", e.name, err)
		}
		if len(e.body) > 0 && (tf == tar.TypeReg || tf == tar.TypeRegA) {
			if _, err := tw.Write(e.body); err != nil {
				t.Fatalf("Write(%q): %v", e.name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar close: %v", err)
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

func TestExtractZipBlocksZipSlip(t *testing.T) {
	badPaths := []string{
		"../evil.txt",
		"sub/../../evil.txt",
		"/abs/evil.txt",
		`\abs\evil.txt`,
		`C:\evil.txt`,
		`c:/evil.txt`,
		`C:evil.txt`,
		`sub\..\..\evil.txt`,
		"a/C:/evil.txt",
	}
	for _, p := range badPaths {
		t.Run(p, func(t *testing.T) {
			dest := t.TempDir()
			z := makeZip(t, []zipEntry{{name: p, body: []byte("boom")}})
			err := extractZipBytes(z, dest)
			if err == nil {
				t.Fatalf("ZipSlip 路径 %q 应当被拦截，却成功解压了", p)
			}
			if !strings.Contains(err.Error(), "不安全的路径") {
				t.Fatalf("报错应说明不安全路径，实际：%v", err)
			}
		})
	}

	t.Run("symlink", func(t *testing.T) {
		dest := t.TempDir()
		z := makeZip(t, []zipEntry{{name: "link", body: []byte("/etc/passwd"), mode: os.ModeSymlink | 0o777}})
		err := extractZipBytes(z, dest)
		if err == nil || !strings.Contains(err.Error(), "符号链接") {
			t.Fatalf("zip 符号链接应当被拦截，实际：%v", err)
		}
	})
}

func TestExtractTarGzBlocksTarSlip(t *testing.T) {
	badPaths := []string{
		"../evil.txt",
		"sub/../../evil.txt",
		"/etc/passwd",
		`\windows\evil.txt`,
		`D:\evil.txt`,
		`d:evil.txt`,
	}
	for _, p := range badPaths {
		t.Run(p, func(t *testing.T) {
			dest := t.TempDir()
			tgz := makeTarGz(t, []tarEntry{{name: p, body: []byte("boom")}})
			err := extractTarGzBytes(tgz, dest)
			if err == nil {
				t.Fatalf("TarSlip 路径 %q 应当被拦截，却成功解压了", p)
			}
			if !strings.Contains(err.Error(), "不安全的路径") {
				t.Fatalf("报错应说明不安全路径，实际：%v", err)
			}
			if _, rerr := readTarGzFiles(tgz); rerr == nil {
				t.Fatalf("readTarGzFiles 也应当拦截不安全路径 %q", p)
			}
		})
	}

	for _, tc := range []struct {
		name string
		tf   byte
	}{
		{"symlink", tar.TypeSymlink},
		{"hardlink", tar.TypeLink},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dest := t.TempDir()
			tgz := makeTarGz(t, []tarEntry{{name: "link", typeflag: tc.tf, linkname: "../target"}})
			err := extractTarGzBytes(tgz, dest)
			if err == nil || !strings.Contains(err.Error(), "不安全的链接") {
				t.Fatalf("%s 应当被拦截，实际：%v", tc.name, err)
			}
		})
	}
}

func TestExtractZipAndTarGzNormal(t *testing.T) {
	destZip := t.TempDir()
	z := makeZip(t, []zipEntry{
		{name: "pkg/", mode: os.ModeDir | 0o755},
		{name: "pkg/bin/tool.exe", body: []byte("MZ-fake"), mode: 0o755},
	})
	if err := extractZipBytes(z, destZip); err != nil {
		t.Fatalf("正常 zip 解压失败：%v", err)
	}
	got, err := os.ReadFile(filepath.Join(destZip, "pkg", "bin", "tool.exe"))
	if err != nil || string(got) != "MZ-fake" {
		t.Fatalf("zip 解出内容不对：%q err=%v", string(got), err)
	}

	destTar := t.TempDir()
	longPath := "ripgrep-15.2.0/" + strings.Repeat("dir/", 30) + "rg"
	tgz := makeTarGz(t, []tarEntry{
		{name: "ripgrep-15.2.0/", typeflag: tar.TypeDir, mode: 0o755},
		{name: longPath, body: []byte("#!/bin/sh\n"), mode: 0o755},
	})
	if err := extractTarGzBytes(tgz, destTar); err != nil {
		t.Fatalf("正常 tar.gz 解压失败：%v", err)
	}
	got, err = os.ReadFile(filepath.Join(destTar, filepath.FromSlash(longPath)))
	if err != nil || string(got) != "#!/bin/sh\n" {
		t.Fatalf("tar.gz 解出内容不对：%q err=%v", string(got), err)
	}

	files, err := readTarGzFiles(tgz)
	if err != nil {
		t.Fatalf("readTarGzFiles 失败：%v", err)
	}
	if string(files[longPath]) != "#!/bin/sh\n" {
		t.Fatalf("readTarGzFiles 长路径内容不对：%q", string(files[longPath]))
	}
}
