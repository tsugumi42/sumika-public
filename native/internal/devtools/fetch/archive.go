// Package fetch 实现 sumika-dev fetch 子命令：跨平台下载并校验开发与 CI 所需的工具与素材
// （rg/fd、文渊圆体、Twemoji、onnxruntime.dll）。只使用 Go 标准库，不调用外部解压程序。
package fetch

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func sha256Bytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func httpGet(ctx context.Context, client *http.Client, url, userAgent, accept string) ([]byte, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败：%w", err)
	}
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("下载失败：%d %s", resp.StatusCode, url)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("读取响应失败：%w", err)
	}
	return data, nil
}

// downloadVerified 下载 url 并核对小写 SHA-256；摘要不匹配返回错误，不写磁盘。
func downloadVerified(ctx context.Context, client *http.Client, url, wantSHA256, userAgent string) ([]byte, error) {
	data, err := httpGet(ctx, client, url, userAgent, "")
	if err != nil {
		return nil, err
	}
	got := sha256Bytes(data)
	if !strings.EqualFold(got, wantSHA256) {
		return nil, fmt.Errorf("摘要对不上，没装（要 %s，下到的是 %s）：%s", wantSHA256, got, url)
	}
	return data, nil
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// validateArchiveEntryPath 检查压缩包内的相对路径，拒绝绝对路径、Windows 盘符路径、NUL 字节与任意 ".." 段（防 ZipSlip/TarSlip）。
// 返回规范化后的正斜杠相对路径（不含前导 "./"）。
func validateArchiveEntryPath(name string) (string, error) {
	if name == "" || strings.ContainsRune(name, '\x00') {
		return "", fmt.Errorf("包里有不安全的路径：%q", name)
	}
	if strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\") {
		return "", fmt.Errorf("包里有不安全的路径：%s", name)
	}
	if len(name) >= 2 && isASCIIAlpha(name[0]) && name[1] == ':' {
		return "", fmt.Errorf("包里有不安全的路径：%s", name)
	}
	norm := strings.ReplaceAll(name, "\\", "/")
	parts := strings.Split(norm, "/")
	clean := make([]string, 0, len(parts))
	for _, p := range parts {
		if p == ".." {
			return "", fmt.Errorf("包里有不安全的路径：%s", name)
		}
		if p == "" || p == "." {
			continue
		}
		if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
			return "", fmt.Errorf("包里有不安全的路径：%s", name)
		}
		clean = append(clean, p)
	}
	return strings.Join(clean, "/"), nil
}

// safeExtractPath 计算压缩包条目落盘路径，确保结果严格位于 destDir 内。
func safeExtractPath(destDir, entryName string) (string, error) {
	cleanSlash, err := validateArchiveEntryPath(entryName)
	if err != nil {
		return "", err
	}
	absDest, err := filepath.Abs(destDir)
	if err != nil {
		return "", err
	}
	if cleanSlash == "" {
		return absDest, nil
	}
	out := filepath.Join(absDest, filepath.FromSlash(cleanSlash))
	rel, err := filepath.Rel(absDest, out)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("包里有不安全的路径：%s", entryName)
	}
	return out, nil
}

// extractZipBytes 将内存中的 zip 安全解压到 destDir，拒绝路径穿越与符号链接。
func extractZipBytes(data []byte, destDir string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("打开 zip 失败：%w", err)
	}
	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("包里有不安全的符号链接：%s", f.Name)
		}
		out, err := safeExtractPath(destDir, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if f.Mode()&0o111 != 0 {
			perm = 0o755
		}
		werr := writeFromReader(out, rc, perm)
		cerr := rc.Close()
		if werr != nil {
			return werr
		}
		if cerr != nil {
			return cerr
		}
	}
	return nil
}

// extractTarGzBytes 将内存中的 .tar.gz 安全解压到 destDir，拒绝路径穿越与链接条目。
func extractTarGzBytes(data []byte, destDir string) error {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("打开 gzip 失败：%w", err)
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("读取 tar 失败：%w", err)
		}
		if hdr.Typeflag == tar.TypeXHeader || hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeGNULongName || hdr.Typeflag == tar.TypeGNULongLink {
			continue
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return fmt.Errorf("包里有不安全的链接条目：%s", hdr.Name)
		}
		out, err := safeExtractPath(destDir, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(out, 0o755); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
				return err
			}
			perm := os.FileMode(0o644)
			if hdr.Mode&0o111 != 0 {
				perm = 0o755
			}
			if err := writeFromReader(out, tr, perm); err != nil {
				return err
			}
		default:
			return fmt.Errorf("包里有不支持的条目类型（%q）：%s", hdr.Typeflag, hdr.Name)
		}
	}
	return nil
}

// readTarGzFiles 在内存中读取 .tar.gz 中的全部普通文件，不落盘、不执行；拒绝路径穿越。
func readTarGzFiles(data []byte) (map[string][]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("打开 gzip 失败：%w", err)
	}
	defer gz.Close()

	files := map[string][]byte{}
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("读取 tar 失败：%w", err)
		}
		if hdr.Typeflag == tar.TypeXHeader || hdr.Typeflag == tar.TypeXGlobalHeader || hdr.Typeflag == tar.TypeGNULongName || hdr.Typeflag == tar.TypeGNULongLink {
			continue
		}
		clean, err := validateArchiveEntryPath(hdr.Name)
		if err != nil {
			return nil, err
		}
		if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeRegA {
			continue
		}
		body, err := io.ReadAll(tr)
		if err != nil {
			return nil, fmt.Errorf("读取 %s 失败：%w", hdr.Name, err)
		}
		files[clean] = body
	}
	return files, nil
}

func writeFromReader(path string, r io.Reader, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, r)
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
