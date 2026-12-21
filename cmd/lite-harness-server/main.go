package main

import (
	"os"
	"os/signal"
	"syscall"

	"github.com/Alphazer01214/lite-harness/internal/app"
)

// version 由 scripts/build.sh 和 scripts/build.ps1 通过
// -ldflags "-X main.version=..." 注入。直接 go build 时保持 dev。
var version = "dev"

func main() {
	os.Exit(run())
}

func run() int {
	address := os.Getenv("LITEHARNESS_HTTP_ADDR")
	if address == "" {
		address = "127.0.0.1:2333"
	}
	// SIGTERM matters on Linux/container stop: keep plugin shutdown orderly.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	server, err := app.Start(address, version)
	if err != nil {
		return 1
	}
	defer server.Close()
	select {
	case <-signals:
	case err := <-server.Errors:
		if err != nil {
			return 1
		}
	}
	return 0
}
