//go:build !windows

package mc

import (
	"os"
	"os/exec"
	"strconv"

	core "ailauncher/corepkg"
	"ailauncher/web"
)

func execGame(c *core.Cfg, id, java string, args []string, log func(string)) error {
	cmd := exec.Command(java, args...)
	cmd.Dir = c.R("game", id)
	f, err := os.Create(c.R("logs", "game-"+id+".log"))
	if err == nil {
		cmd.Stdout, cmd.Stderr = f, f
		defer f.Close()
	}
	web.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	log("游戏已启动，PID=" + strconv.Itoa(cmd.Process.Pid))
	pid := cmd.Process.Pid
	go func() { cmd.Wait(); log("游戏退出，PID=" + strconv.Itoa(pid)) }()
	return nil
}


