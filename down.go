package down

import (
	"strconv"
	"crypto/sha1"
	"errors"
	"ailauncher/ht"
	"io"

	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

var (
	mu   sync.Mutex
	n    int
	last = map[string]bool{}
)

// Sum 计算文件 SHA1
func Sum(p string) string {
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha1.New()
	io.Copy(h, f)
	return hexEnc(h.Sum(nil))
}

// OK 判断本地文件是否已完整
func OK(p string, size int64, sum string) bool {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return false
	}
	if size > 0 && st.Size() != size {
		return false
	}
	if sum != "" && !strings.EqualFold(Sum(p), sum) {
		return false
	}
	return true
}

// Get 下载：主地址直连官方，失败按顺序尝试备用（镜像），全程校验 SHA1
func Get(rawurl, dest, sum string, size int64, mirrors []string, log func(string)) error {
	if OK(dest, size, sum) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	var lastErr error
	for i, u := range append([]string{rawurl}, mirrors...) {
		if u == "" {
			continue
		}
		if i > 0 {
			log("换源重试：" + host(u))
		}
		if lastErr = fetch(u, dest, sum, size); lastErr == nil {
			mu.Lock()
			n++
			c := n
			mu.Unlock()
			if c%50 == 0 {
				log("已完成 " + strconv.Itoa(c) + " 个文件")
			}
			return nil
		}
	}
	return lastErr
}

func host(u string) string {
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	if i := strings.IndexByte(u, '/'); i >= 0 {
		u = u[:i]
	}
	return u
}

func fetch(u, dest, sum string, size int64) error {
	resp, err := ht.Get(u)
	if err != nil {
		return err
	}
	defer resp.Close()
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	w, err := io.Copy(f, io.LimitReader(resp.Body, 1<<40))
	f.Close()
	if err != nil {
		os.Remove(tmp)
		return err
	}
	if size > 0 && w != size {
		os.Remove(tmp)
		return errors.New("长度不符 " + strconv.FormatInt(w, 10) + "≠" + strconv.FormatInt(size, 10))
	}
	if sum != "" && !strings.EqualFold(Sum(tmp), sum) {
		os.Remove(tmp)
		return errors.New("SHA1 校验失败")
	}
	return os.Rename(tmp, dest)
}

// Fetch 取一个小文件内容（清单类）
func Fetch(u string, limit int64) ([]byte, error) {
	resp, err := ht.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Close()
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// Name 从 URL 取文件名
func Name(u string) string { return path.Base(strings.SplitN(u, "?", 2)[0]) }

// FetchH 带一个自定义请求头的 GET
func FetchH(u string, limit int64, k, v string) ([]byte, error) {
	resp, err := ht.GetH(u, k, v)
	if err != nil {
		return nil, err
	}
	defer resp.Close()
	return io.ReadAll(io.LimitReader(resp.Body, limit))
}

// hexEnc 十六进制小写（替代 encoding/hex）
func hexEnc(b []byte) string {
	const h = "0123456789abcdef"
	s := make([]byte, len(b)*2)
	for i, c := range b {
		s[i*2], s[i*2+1] = h[c>>4], h[c&15]
	}
	return string(s)
}
