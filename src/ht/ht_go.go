//go:build android

package ht

import (
	"context"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"ailauncher/jsn"
)

// 安卓：内置 Go 原生网络栈（手机上没有 curl）。
//
// 两个安卓特有的坑，都已在 v1.2 手机端实际踩过：
//  1. 安卓没有标准 /etc/resolv.conf，Go 解析器回退 [::1]:53 被拒 →
//     所有域名解析失败（build 5 卡「加载中」的根因）→ 显式公共 DNS。
//  2. 部分运营商/内网封锁 UDP 53 出站 → 公共 DNS 也失灵 →
//     自动降级 DoH（DNS over HTTPS，443 端口，直连 IP 无需解析）。
//
// 解析顺序：UDP DNS（阿里/腾讯/114/谷歌/CF）→ DoH（阿里 223.5.5.5 →
// Cloudflare 1.1.1.1）。UDP 成功过就记住，后续不再反复试。

var dnsServers = []string{
	"223.5.5.5:53",    // 阿里公共 DNS
	"119.29.29.29:53", // 腾讯 DNSPod
	"114.114.114.114:53",
	"8.8.8.8:53", // Google
	"1.1.1.1:53", // Cloudflare
}

var useDoh int32 // 0=先 UDP；UDP 失败过一次后置 1，先 DoH

func dialDNS(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 2 * time.Second}
	for _, s := range dnsServers {
		if c, err := d.DialContext(ctx, "udp", s); err == nil {
			return c, nil
		}
	}
	return d.DialContext(ctx, network, address)
}

func udpResolve(host string) []net.IP {
	r := &net.Resolver{PreferGo: true, Dial: dialDNS}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if ips, err := r.LookupIP(ctx, "ip4", host); err == nil && len(ips) > 0 {
		return ips
	}
	if ips, err := r.LookupIP(ctx, "ip", host); err == nil && len(ips) > 0 {
		return ips
	}
	return nil
}

// dohResolve DoH JSON API（直连 IP，无需解析；AliDNS/CF 的证书均覆盖 IP SAN）
func dohResolve(host string) []net.IP {
	c := &http.Client{Timeout: 8 * time.Second}
	for _, base := range []string{"https://223.5.5.5/resolve?name=", "https://1.1.1.1/dns-query?name="} {
		req, err := http.NewRequest("GET", base+host+"&type=A", nil)
		if err != nil {
			continue
		}
		req.Header.Set("Accept", "application/dns-json")
		resp, err := c.Do(req)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		resp.Body.Close()
		if err != nil {
			continue
		}
		v, err := jsn.Parse(b)
		if err != nil {
			continue
		}
		ans := v.Get("Answer")
		if ans == nil {
			continue
		}
		var ips []net.IP
		for i := 0; i < ans.Len(); i++ {
			if ip := net.ParseIP(strings.TrimSpace(ans.At(i).Get("data").S2(""))); ip != nil && ip.To4() != nil {
				ips = append(ips, ip)
			}
		}
		if len(ips) > 0 {
			return ips
		}
	}
	return nil
}

func resolveHost(host string) ([]net.IP, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IP{ip}, nil
	}
	if atomic.LoadInt32(&useDoh) == 0 {
		if ips := udpResolve(host); ips != nil {
			return ips, nil
		}
		atomic.StoreInt32(&useDoh, 1) // UDP 失败，后续直接走 DoH
	}
	if ips := dohResolve(host); ips != nil {
		return ips, nil
	}
	// 最后再给 UDP 一次机会（可能网络刚恢复）
	if ips := udpResolve(host); ips != nil {
		atomic.StoreInt32(&useDoh, 0)
		return ips, nil
	}
	return nil, &net.DNSError{Err: "所有 DNS（UDP + DoH）均不可达", Name: host}
}

func dialTCP(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := resolveHost(host)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{Timeout: 15 * time.Second}
	var last error
	for _, ip := range ips {
		c, e := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), port))
		if e == nil {
			return c, nil
		}
		last = e
	}
	if last == nil {
		last = &net.DNSError{Err: "无可达地址", Name: host}
	}
	return nil, last
}

var transport = &http.Transport{
	DialContext:           dialTCP,
	TLSHandshakeTimeout:   15 * time.Second,
	ResponseHeaderTimeout: 45 * time.Second,
	MaxIdleConns:          8,
	IdleConnTimeout:       60 * time.Second,
}

var client = &http.Client{Timeout: 120 * time.Second, Transport: transport}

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
