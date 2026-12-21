package main

import (
	"os"
	"sync"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type plugin struct {
	sdk        *pluginsdk.Plugin
	configMu   sync.RWMutex
	cfg        config
	configPath string

	history     historyCache
	contextMu   sync.Mutex
	contexts    map[string]contextCacheEntry
	lastContext string
	contextSeq  uint64
	adviceSent  []adviceTurn // guarded by contextMu

	skillMu        sync.Mutex
	skillKey       string
	skillSkills    []skillInfo
	skillErrors    []string
	skillScannedAt time.Time

	mcp *mcpManager

	// compactionFailures 记录 session → 最近一次压缩失败的 turnID；
	// 同一 turn 内不再自动重试，避免每步都等一次超时。
	compactionMu       sync.Mutex
	compactionFailures map[string]string
}

func createPlugin() *plugin {
	cfg, err := loadConfig(configPath)
	if err != nil {
		logf("load config: %v", err)
		os.Exit(1)
	}
	return &plugin{
		sdk:                pluginsdk.NewPlugin("prompter"),
		cfg:                cfg,
		configPath:         configPath,
		contexts:           make(map[string]contextCacheEntry),
		compactionFailures: make(map[string]string),
	}
}

func (p *plugin) currentConfig() config {
	p.configMu.RLock()
	defer p.configMu.RUnlock()
	return p.cfg
}
