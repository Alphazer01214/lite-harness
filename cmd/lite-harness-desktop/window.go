package main

import (
	"net/url"

	"github.com/egoist/mygo"
)

const appName = "Lite Harness"

func openWindow(address string) *mygo.Window {
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:    appName,
		URL:      address,
		Width:    1280,
		Height:   840,
		StateKey: "main",
		// Plugin pages use the existing Browser Bridge, never desktop IPC.
		Page: mygo.PageOptions{Untrusted: true, DevTools: mygo.DevToolsDisabled},
	})
	win.Page().OnDidFailLoad(func(err *mygo.LoadError) {
		mygo.Dialog.Error("无法加载 Lite Harness", err.Error())
	})
	win.Page().SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		u, err := url.Parse(req.URL)
		if req.UserInitiated && err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") {
			go mygo.Shell.OpenExternal(req.URL)
		}
		return nil
	})
	win.Page().OnWillDownload(func(e *mygo.DownloadEvent) {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: win, DefaultPath: e.SuggestedName})
		if err != nil || path == "" {
			e.PreventDefault()
			return
		}
		e.Path = path
	})
	return win
}
