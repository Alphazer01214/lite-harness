package main

import (
	"errors"
	"log"
	"net"
	"os"
	"strconv"

	"github.com/Alphazer01214/lite-harness/internal/app"
	"github.com/egoist/mygo"
)

var version = "dev"

func main() {
	mygo.App.SetName(appName)
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	var server *app.Server
	var window *mygo.Window
	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		if window != nil {
			if window.IsMinimized() {
				window.Restore()
			}
			window.Focus()
		}
	})
	mygo.App.WhenReady(func() {
		address, err := listenAddress(os.Getenv("LITEHARNESS_HTTP_ADDR"))
		if err == nil {
			server, err = app.StartDesktop(address, version)
		}
		if err != nil {
			mygo.Dialog.Error("无法启动 Lite Harness", err.Error())
			mygo.App.Quit()
			return
		}
		window = openWindow(server.URL)
		go func() {
			if err := <-server.Errors; err != nil {
				mygo.Dialog.Error("WebUI 服务已停止", err.Error())
				mygo.App.Quit()
			}
		}()
	})
	// MyGo quits when the last window closes. Drain plugins after the UI
	// loop stops, before the process releases the single-instance lock.
	defer func() {
		if server != nil {
			server.Close()
		}
	}()
	return mygo.App.Run()
}

func listenAddress(address string) (string, error) {
	if address == "" {
		return "127.0.0.1:0", nil
	}
	host, port, err := net.SplitHostPort(address)
	_, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil {
		return "", errors.New("LITEHARNESS_HTTP_ADDR 格式无效，请使用 127.0.0.1:端口")
	}
	switch host {
	case "", "0.0.0.0", "localhost":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	default:
		if !net.ParseIP(host).IsLoopback() {
			return "", errors.New("桌面版仅支持本机回环地址，请检查 LITEHARNESS_HTTP_ADDR")
		}
	}
	return net.JoinHostPort(host, port), nil
}
