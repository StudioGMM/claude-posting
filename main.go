// claude-posting — 사진 분석 기반 블로그 포스팅 초안 생성 위젯
//
// 포트: 7761
// 로그: $POSTING_LOG_DIR/posting.log (기본: 실행 파일 위치)

package main

import (
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/getlantern/systray"
)

const postingPort = "7761"

var logPath string

func init() {
	if dir := os.Getenv("POSTING_LOG_DIR"); dir != "" {
		logPath = filepath.Join(dir, "posting.log")
	} else {
		exe, _ := os.Executable()
		logPath = filepath.Join(filepath.Dir(exe), "posting.log")
	}
}

func main() {
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err == nil {
		log.SetOutput(f)
		defer f.Close()
	}
	log.SetFlags(log.Ldate | log.Ltime)
	log.Println("POSTING 시작")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		systray.Quit()
	}()

	go func() {
		log.Printf("POSTING 서버 시작: :%s", postingPort)
		if err := runServer(postingPort); err != nil {
			log.Fatalf("서버 오류: %v", err)
		}
	}()

	systray.Run(onReady, func() {
		log.Println("POSTING 종료")
	})
}

func onReady() {
	systray.SetTitle("🟢 포스팅")
	systray.SetTooltip("포스팅 초안 작성기")

	mOpen := systray.AddMenuItem("📝 포스팅 열기", "http://localhost:7761/")
	systray.AddSeparator()
	mQuit := systray.AddMenuItem("🚪 종료", "위젯 종료")

	for {
		select {
		case <-mOpen.ClickedCh:
			// macOS: 기본 브라우저에서 열기
			exec.Command("open", "http://localhost:"+postingPort+"/").Start()
		case <-mQuit.ClickedCh:
			systray.Quit()
			return
		}
	}
}
