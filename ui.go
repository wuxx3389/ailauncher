//go:build !android

package ui

import (
	_ "embed"
	"os/exec"
	"runtime"

	"ailauncher/web"
)

//go:embed index.html
var indexHTML string

// bridge 把同步 RPC 调用注入页面：window.__aja(method, {args}) -> 后端
// 页面与 RPC 服务同源（均由 127.0.0.1 本地服务提供），XHR 走相对路径 /rpc。
const bridge = `
(function(){
  window.__aja=function(m,a){
    try{
      var b=JSON.stringify({m:m,a:a||{}});
      var x=new XMLHttpRequest();
      x.open('POST','/rpc',false);
      x.setRequestHeader('Content-Type','text/plain;charset=utf-8');
      x.send(b);
      return JSON.parse(x.responseText);
    }catch(e){return {err:String(e)};}
  };
})();
`

// Page 返回注入桥接后的页面
func Page() string {
	for _, m := range []string{"/*__BRIDGE__*/"} {
		if len(indexHTML) > len(m) {
			for i := 0; i+len(m) <= len(indexHTML); i++ {
				if indexHTML[i:i+len(m)] == m {
					return indexHTML[:i] + bridge + indexHTML[i+len(m):]
				}
			}
		}
	}
	return indexHTML
}

// Window = 本地服务 + 系统默认浏览器（无 cgo，体积小）
type Window struct {
	addr string
}

// Open 启动本地服务并调用系统默认浏览器打开页面
func Open(h web.Handler, version string) (*Window, error) {
	addr, err := web.Serve(h, Page())
	if err != nil {
		return nil, err
	}
	url := "http://" + addr + "/"
	openBrowser(url)
	return &Window{addr: addr}, nil
}

// Run 阻塞直到收到退出信号（服务一直在跑）
func (w *Window) Run() {
	select {}
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
}
