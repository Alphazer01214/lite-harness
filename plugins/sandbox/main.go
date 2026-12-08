package main

import (
	"fmt"
	"os"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func main() {
	cfg, err := loadConfig(configFile)
	if err != nil {
		logf("load config: %v", err)
		cfg = defaultConfig()
	}

	sdk := pluginsdk.NewPlugin("sandbox")
	p := newPlugin(sdk, cfg, configFile)
	p.ui = sdk.WebUI()

	// Consumers intercept the seam list below; each one Proceeds to the next hop.
	for _, seam := range defaultSeams {
		sdk.Consume(seam.Capability, seam.Method, p.handleSeam)
	}

	sdk.Register("sandbox", "check", p.handleCheck)
	sdk.Register("sandbox", "pending.list", p.handlePendingList)
	sdk.Register("sandbox", "decide", p.handleDecide)
	sdk.Register("sandbox", "settings.get", p.handleSettingsGet)
	sdk.Register("sandbox", "settings.save", p.handleSettingsSave)

	if err := sdk.Serve(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
