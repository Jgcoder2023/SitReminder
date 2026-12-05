// 临时调试用的「假 Gitee」：把当前 exe 当成新版本 9.9.9 发布出去，
// 用来端到端验证「检查 → 下载 → 校验 → 重启替换」整条链路。用完即删。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:18080", "监听地址")
	exe := flag.String("file", "bin/sitreminder.exe", "要当作更新包发布的文件")
	version := flag.String("version", "9.9.9", "对外声称的版本号")
	flag.Parse()

	data, err := os.ReadFile(*exe)
	if err != nil {
		log.Fatalf("读取 %s 失败: %v", *exe, err)
	}
	sum := sha256.Sum256(data)
	sums := fmt.Sprintf("%s  SitReminder.exe\n", hex.EncodeToString(sum[:]))
	base := "http://" + *addr

	mux := http.NewServeMux()
	mux.HandleFunc("/repos/gongji/SitReminder/releases", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `[{"id":1,"tag_name":"v%s","name":"测试版本 %s","body":"这是一个用于验证自更新链路的假版本。","prerelease":false,
          "assets":[
            {"name":"sha256sums.txt","size":%d,"browser_download_url":"%s/dl/sha256sums.txt"},
            {"name":"SitReminder.exe","size":%d,"browser_download_url":"%s/dl/SitReminder.exe"}
          ]}]`, *version, *version, len(sums), base, len(data), base)
	})
	mux.HandleFunc("/dl/sha256sums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, sums)
	})
	mux.HandleFunc("/dl/SitReminder.exe", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		_, _ = w.Write(data)
	})
	log.Printf("假 Gitee 已启动：%s（版本 %s，包 %d 字节）", *addr, *version, len(data))
	log.Fatal(http.ListenAndServe(*addr, mux))
}
