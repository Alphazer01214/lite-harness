package main

import (
	"fmt"
	"os"
	"sync"
	"sync/atomic"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

type plugin struct {
	sdk               *pluginsdk.Plugin
	cfg               config
	configPath        string
	configDiagnostics []diagnostic

	configMu       sync.RWMutex
	configRevision int64

	mu          sync.Mutex
	catalog     *catalog
	refreshing  bool
	refreshDone chan struct{}
	seq         atomic.Int64
}

func createPlugin() *plugin {
	cfg, diagnostics, err := loadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tools: load config: %v\n", err)
	}
	for _, item := range diagnostics {
		fmt.Fprintf(os.Stderr, "tools: %s: %s\n", item.Code, item.Message)
	}
	return &plugin{
		sdk:               pluginsdk.NewPlugin("tools"),
		cfg:               cfg,
		configPath:        configPath,
		configDiagnostics: diagnostics,
	}
}

func (p *plugin) currentConfig() config {
	p.configMu.RLock()
	defer p.configMu.RUnlock()
	return p.cfg
}

func (p *plugin) replaceConfig(cfg config) {
	p.configMu.Lock()
	p.cfg = cfg
	p.configMu.Unlock()
}

// invalidateCatalog forces the next list/call to rebuild the catalog and
// discards a refresh that started with the previous configuration.
func (p *plugin) invalidateCatalog() {
	p.mu.Lock()
	p.catalog = nil
	p.configRevision++
	p.mu.Unlock()
}
