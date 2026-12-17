package main

import (
	"fmt"
	"net/http"
	"os"
	"sync"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type plugin struct {
	slots  pluginsdk.Limiter[string]
	mu     sync.Mutex
	sdk    *pluginsdk.Plugin
	cfg    config
	client *http.Client
}

func createPlugin() *plugin {
	cfg, err := loadConfig("config.json")
	if err != nil {
		fmt.Fprintf(os.Stderr, "llm-openai: load config: %v\n", err)
	}
	return &plugin{
		sdk:    pluginsdk.NewPlugin("llm-openai"),
		cfg:    cfg,
		client: &http.Client{},
	}
}
