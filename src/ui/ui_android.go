//go:build android

package ui

import (
	_ "embed"

	"ailauncher/web"
)

//go:embed index.html
var indexHTML string

//go:embed mob.html
var mobHTML string

// bridge 桌面同款同步 XHR，Android WebView 里同样可用（同源 /rpc）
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

func inject(s string) string {
	const m = "/*__BRIDGE__*/"
	for i := 0; i+len(m) <= len(s); i++ {
		if s[i:i+len(m)] == m {
			return s[:i] + bridge + s[i+len(m):]
		}
	}
	return s
}

// Page 手机端：使用触屏优先的 mob.html（桌面版 index.html 不参与该构建）
func Page() string { return inject(mobHTML) }

// Window = 本地服务（Android 壳的 WebView 加载 http://127.0.0.1:<AIL_PORT>）
type Window struct{ addr string }

// Open 启动本地服务（固定端口由 AIL_PORT 指定）
func Open(h web.Handler, version string) (*Window, error) {
	addr, err := web.Serve(h, Page())
	if err != nil {
		return nil, err
	}
	return &Window{addr: addr}, nil
}

// Run 阻塞
func (w *Window) Run() { select {} }

// 保留桌面页 embed，避免 index.html 在 android 构建中变成未使用变量
var _ = indexHTML
