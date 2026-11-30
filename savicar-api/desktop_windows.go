//go:build windows

package main

import (
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/getlantern/systray"

	"savicar-api/icon"
)

// runDesktopShell opens the browser once the server answers and shows the
// system tray icon (right-click to open the browser or quit). It blocks.
func runDesktopShell() {
	go func() {
		for {
			resp, err := http.Get("http://localhost:8080/index.html")
			if err == nil {
				resp.Body.Close()
				exec.Command("cmd", "/c", "start", "http://localhost:8080/service-orders").Start()
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
	}()

	systray.Run(func() {
		systray.SetIcon(icon.Load())
		systray.SetTitle("Savicar")
		systray.SetTooltip("Savicar — servidor rodando em localhost:8080")

		mOpen := systray.AddMenuItem("Abrir no navegador", "Abre o sistema no navegador padrão")
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("Encerrar", "Para o servidor e fecha o aplicativo")

		for {
			select {
			case <-mOpen.ClickedCh:
				exec.Command("cmd", "/c", "start", "http://localhost:8080/service-orders").Start()
			case <-mQuit.ClickedCh:
				systray.Quit()
				os.Exit(0)
			}
		}
	}, nil)
}
