//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
)

type noopJob struct{}

func (noopJob) Close() {}

func assignBrowserProcess(cmd *exec.Cmd) (browserJob, error) {
	return noopJob{}, nil
}

func findBrowserExecutable(configured string) (string, error) {
	if configured != "" {
		path := os.ExpandEnv(configured)
		info, err := os.Stat(path)
		if err != nil || info.IsDir() {
			return "", fmt.Errorf("browser_path does not point to an executable: %s", configured)
		}
		return path, nil
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", fmt.Errorf("Chrome or Edge was not found; set browser_path in config.json")
}
