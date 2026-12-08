package main

import "github.com/Alphazer01214/lite-harness/pluginsdk"

type plugin struct {
	sdk *pluginsdk.Plugin
}

func createPlugin() *plugin {
	return &plugin{sdk: pluginsdk.NewPlugin("git-tool")}
}
