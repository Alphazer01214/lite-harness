package main

import (
	"fmt"
	"os"
)

func (p *plugin) registerHandlers() {
	p.sdk.Register("tool", "list", p.handleList)
	p.sdk.Register("tool", "call", p.handleCall)
	p.sdk.Register("tool", "settings.get", p.handleSettingsGet)
	p.sdk.Register("tool", "settings.save", p.handleSettingsSave)
}

func main() {
	p := createPlugin()
	p.registerHandlers()

	if err := p.sdk.Serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
