//go:build android

package ht

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// 安卓：内置 Go 原生网络栈（手机上没有 curl）。
//
// 关键点：安卓没有标准的 /etc/resolv.conf，Go 的纯 Go DNS 解析器读不到
// 系统配置后会回退到 [::1]:53（本机回环），必然 connection refused，
// 导致所有域名解析失败（v1.2 手机端「版本清单获取失败」的根因）。
// 因此这里显式指定公共 DNS（中国大陆优先，其次国际），解析失败再回退系统解析。

var dnsServers = []string{
	"223.5.5.5:53",      // 阿里公共 DNS
	"119.29.29.29:53",   // 腾讯 DNSPod
	"114.114.114.114:53",
	"8.8.8.8:53",        // Google
	"1.1.1.1:53",        // Cloudflare
}

func dialDNS(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	for _, s := range dnsServers {
		if c, err := d.DialContext(ctx, "udp", s); err == nil {
			return c, nil
		}
	}
	// 公共 DNS 全部不可达（如内网只允许内部 DNS）：回退系统配置
	return d.DialContext(ctx, network, address)
}

var dialer = &net.Dialer{
	Timeout:  30 * time.Second,
	Resolver: &net.Resolver{PreferGo: true, Dial: dialDNS},
}

var transport = &http.Transport{
	DialContext:           dialer.DialContext,
	TLSHandshakeTimeout:   20 * time.Second,
	ResponseHeaderTimeout: 60 * time.Second,
	MaxIdleConns:          8,
	IdleConnTimeout:       60 * time.Second,
}

var client = &http.Client{Timeout: 180 * time.Second, Transport: transport}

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
