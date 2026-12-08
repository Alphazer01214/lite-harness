package main

import (
	"fmt"
	"os"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type plugin struct {
	sdk *pluginsdk.Plugin
}

func newPlugin() *plugin {
	return &plugin{
		sdk: pluginsdk.NewPlugin("shell-tools"),
	}
}

func (p *plugin) registerHandlers() {
	p.sdk.Register("shell", "info", p.handleInfo)
	p.sdk.Register("shell", "execute", p.handleExecute)
}

func main() {
	plugin := newPlugin()
	plugin.registerHandlers()

	if err := plugin.sdk.Serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
