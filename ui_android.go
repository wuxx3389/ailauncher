//go:build android

package ui

import (
	_ "embed"

	"ailauncher/web"
)

//go:embed index.html
var indexHTML string

// bridge 与桌面版相同：页面由本地服务同源提供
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
	const m = "/*__BRIDGE__*/"
	for i := 0; i+len(m) <= len(indexHTML); i++ {
		if indexHTML[i:i+len(m)] == m {
			return indexHTML[:i] + bridge + indexHTML[i+len(m):]
		}
	}
	return indexHTML
}

// Window = 本地服务（Android 壳的 WebView 会加载 http://127.0.0.1:<AIL_PORT>）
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
