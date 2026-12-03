package main

import (
	"fmt"
	"os"
)

func main() {
	plugin, err := newPlugin()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	preparePlatform()
	plugin.registerHandlers()

	err = plugin.sdk.Serve()
	plugin.shutdown()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
