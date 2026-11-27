//go:build android

package ht

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// 安卓：内置 Go 原生网络栈（手机上没有 curl）。
// net/http 自带 TLS / 压缩 / 重定向，超时与桌面 curl 的 --max-time 对齐。

var client = &http.Client{Timeout: 180 * time.Second}

// Get 发起 GET 请求
func Get(rawurl string) (*Resp, error) { return GetH(rawurl, "", "") }

// GetH 带一个自定义请求头
func GetH(rawurl, hk, hv string) (*Resp, error) {
	req, err := http.NewRequest("GET", rawurl, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ailauncher/1.2")
	if hk != "" {
		req.Header.Set(hk, hv)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	h := map[string]string{}
	for k, vv := range resp.Header {
		if len(vv) > 0 {
			h[strings.ToLower(k)] = vv[0]
		}
	}
	var n int64
	if cl, ok := strconv.ParseInt(h["content-length"], 10, 64); ok == nil {
		n = cl
	}
	if resp.StatusCode != 200 {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return &Resp{Status: resp.StatusCode, Header: h}, ErrStatus
	}
	return &Resp{Status: resp.StatusCode, Header: h, Body: resp.Body, closer: resp.Body, n: n}, nil
}
