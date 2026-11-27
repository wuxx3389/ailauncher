package ht

import (
	"errors"
	"io"
	"os/exec"
)

// 极简 HTTP 客户端，双实现：
//   - 桌面（ht_curl.go）：HTTPS 走系统自带 curl（Win10+/macOS/Linux 均内置），
//     避免 crypto/tls 拖累体积。
//   - 安卓（ht_go.go）：Go 原生 net/http —— 手机上没有 curl，必须内置网络栈，
//     否则版本/模组/服务器所有请求全部失败（v1.2 手机端卡「加载中」的根因）。

var ErrStatus = errors.New("http status")

// Resp 响应
type Resp struct {
	Status int
	Header map[string]string
	Body   io.Reader
	cmd    *exec.Cmd
	closer io.Closer
	n      int64
}

func (r *Resp) Close() {
	if r.cmd != nil && r.cmd.Process != nil {
		r.cmd.Process.Kill()
		r.cmd.Wait()
	}
	if r.closer != nil {
		r.closer.Close()
	}
}

// Length 已知的内容长度（0 表示未知）
func (r *Resp) Length() int64 { return r.n }
