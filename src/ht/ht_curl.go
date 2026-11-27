//go:build !android

package ht

import (
	"bufio"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// Get 发起 GET 请求（桌面：HTTPS 由 curl 完成，含压缩/重定向/超时）
func Get(rawurl string) (*Resp, error) { return GetH(rawurl, "", "") }

// GetH 带一个自定义请求头
func GetH(rawurl, hk, hv string) (*Resp, error) {
	args := []string{"-sSL", "--max-time", "180", "-i", "-A", "ailauncher/1.2"}
	if hk != "" {
		args = append(args, "-H", hk+": "+hv)
	}
	args = append(args, rawurl)
	cmd := exec.Command("curl", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	br := bufio.NewReaderSize(stdout, 64*1024)
	status, err := br.ReadString('\n')
	if err != nil {
		r := &Resp{cmd: cmd}
		r.Close()
		return nil, err
	}
	// 可能有多段（重定向历史），取最后一段 200 状态行
	code := 0
	for {
		f := strings.Fields(strings.TrimSpace(status))
		if len(f) >= 2 {
			code, _ = strconv.Atoi(f[1])
		}
		h := map[string]string{}
		for {
			l, err := br.ReadString('\n')
			if err != nil {
				r := &Resp{cmd: cmd}
				r.Close()
				return nil, err
			}
			l = strings.TrimRight(l, "\r\n")
			if l == "" {
				break
			}
			if i := strings.IndexByte(l, ':'); i > 0 {
				h[strings.ToLower(strings.TrimSpace(l[:i]))] = strings.TrimSpace(l[i+1:])
			}
		}
		if code == 100 { // 1xx 继续
			status, err = br.ReadString('\n')
			if err != nil {
				r := &Resp{cmd: cmd}
				r.Close()
				return nil, err
			}
			continue
		}
		r := &Resp{Status: code, Header: h, Body: br, cmd: cmd}
		if n, ok := strconv.ParseInt(h["content-length"], 10, 64); ok == nil {
			r.n = n
		}
		if code != 200 {
			return r, ErrStatus
		}
		return r, nil
	}
}
