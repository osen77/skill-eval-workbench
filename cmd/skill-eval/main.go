package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"skill-eval/internal/workbench"
)

func main() {
	root := flag.String("root", ".", "工作台工程目录")
	port := flag.Int("port", 4783, "监听端口")
	dataDir := flag.String("data", "", "数据目录，默认 <root>/.data")
	seed := flag.String("seed", "auto", "首次启动导入示例数据的 ppt-optimization 目录；auto 取 root 旁边的同名目录（不存在就空平台启动），none 不导入")
	maxJobs := flag.Int("max-jobs", 10, "本机（Claude Code / CPA）同时执行的任务上限")
	maxDoubao := flag.Int("max-doubao", 10, "同时在途的豆包运行上限")
	workRoot := flag.String("work-root", "", "本机生成目录根；放在任何 CLAUDE.md 祖先目录之外，避免生成会话加载个人规则")
	profile := flag.String("profile", "personal", "personal：本机个人服务；team：团队服务，不在服务器上调用模型")
	listen := flag.String("listen", "127.0.0.1", "监听地址；团队服务在反向代理后面时保持 127.0.0.1")
	flag.Parse()
	absolute, err := filepath.Abs(*root)
	if err != nil {
		log.Fatal(err)
	}
	data := *dataDir
	if data == "" {
		data = filepath.Join(absolute, ".data")
	}
	ppt := *seed
	switch ppt {
	case "none":
		ppt = ""
	case "auto":
		ppt = filepath.Join(filepath.Dir(absolute), "ppt-optimization")
		if _, err = os.Stat(filepath.Join(ppt, "skill-version")); err != nil {
			log.Printf("没有找到 %s，不导入示例数据，以空平台启动", ppt)
			ppt = ""
		}
	default:
		if _, err = os.Stat(filepath.Join(ppt, "skill-version")); err != nil {
			log.Fatal("找不到示例数据目录：", err)
		}
	}
	service, err := workbench.New(absolute, data, ppt)
	if err != nil {
		log.Fatal(err)
	}
	if err = service.SetWorkRoot(*workRoot); err != nil {
		log.Fatal(err)
	}
	service.SetMaxJobs(*maxJobs, *maxDoubao)
	if err = service.SetProfile(*profile); err != nil {
		log.Fatal(err)
	}
	addr := fmt.Sprintf("%s:%d", *listen, *port)
	server := &http.Server{Addr: addr, Handler: service.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("Skill 评测已启动（%s）：http://%s；真实生成默认暂停", *profile, addr)
	log.Fatal(server.ListenAndServe())
}
