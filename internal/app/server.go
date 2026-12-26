// Package app owns the Host, WebUI and HTTP listener shared by both entry points.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Alphazer01214/lite-harness/internal/host"
	"github.com/Alphazer01214/lite-harness/internal/logging"
	"github.com/Alphazer01214/lite-harness/internal/plugin"
	"github.com/Alphazer01214/lite-harness/internal/webui"
	"github.com/Alphazer01214/lite-harness/protocol"
)

type Server struct {
	URL string
	// Errors reports an unexpected Serve failure and closes on shutdown.
	Errors <-chan error
	close  func()
}

// Close waits for the plugins and the HTTP server to stop.
func (s *Server) Close() { s.close() }

const releasesURL = "https://github.com/Alphazer01214/lite-harness/releases"

// Start binds the listener before launching any plugins. Port zero lets the
// operating system choose the port without a separate availability check.
func Start(address, version string) (*Server, error) {
	return start(address, version, pluginsDir(), "")
}

// StartDesktop keeps interface preferences independent of the dynamic loopback port.
func StartDesktop(address, version string) (*Server, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	return start(address, version, pluginsDir(), filepath.Join(dir, "Lite Harness", "interface.json"))
}

func start(address, version, pluginDir, preferencesPath string) (*Server, error) {
	logOut, closeLog := setupLogOutput()
	logf := func(level, format string, args ...any) {
		logLine(logOut, level, format, args...)
	}

	logf("INFO", "%s %s", strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"), version)
	discoveries := plugin.ScanRoot(pluginDir)
	registry, diagnostics := webui.NewRegistry(discoveries)
	for _, diagnostic := range diagnostics {
		logf("WARN", "scan: %s", diagnostic)
	}

	listener, err := net.Listen("tcp", address)
	if err != nil {
		logf("ERROR", "webui listen: %v", err)
		closeLog()
		return nil, fmt.Errorf("webui listen: %w", err)
	}

	// Build the Host first and start it only after the UI publisher is wired in:
	// plugins publish ui.state as soon as they boot, and an unmounted publisher
	// would answer ui_not_mounted.
	h := host.New(discoveries, func(message string) {
		logf("INFO", "%s", message)
	})
	h.SetPluginDir(pluginDir)
	h.SetTraceFunc(traceTo(logOut, traceMode()))

	uiServer := webui.NewServer(registry, h)
	uiServer.SetAppInfo(webui.AppInfo{Version: version, ReleasesURL: releasesURL})
	if preferencesPath != "" {
		uiServer.SetDesktopPreferences(preferencesPath)
	}
	uiServer.SetLogFunc(func(format string, args ...any) {
		logf("INFO", format, args...)
	})
	uiServer.SetPluginManager(h)
	h.SetUIPublisher(uiServer)

	h.Start()

	mounted := h.GetMountedPlugins()
	sort.Strings(mounted)
	logf("INFO", "mounted: %v", mounted)

	server := &http.Server{
		Handler:           uiServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serverErrors := make(chan error, 1)
	go func() {
		defer close(serverErrors)
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logf("ERROR", "webui serve: %v", err)
			serverErrors <- err
		}
	}()

	url := serverURL(listener.Addr().String())
	logf("INFO", "webui: %s", url)
	shutdown := sync.OnceFunc(func() {
		defer closeLog()
		// Shut down in dependency order. Host.Close marks the Host closed before
		// closing plugin stdin, so plugin exits are expected and not logged as
		// failures. It has its own grace period for plugin exit.
		h.Close()

		// SSE and call attach connections never go idle on their own; retire them
		// so http.Server.Shutdown does not wait for browser streams until timeout.
		uiServer.Close()

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			// A handler that failed to drain must not keep the process alive: drop
			// the remaining connections and finish the shutdown.
			_ = server.Close()
		}
		logf("INFO", "shutting down…")
	})
	return &Server{URL: url, Errors: serverErrors, close: shutdown}, nil
}

func setupLogOutput() (io.Writer, func()) {
	path := strings.TrimSpace(os.Getenv("LITEHARNESS_LOG_FILE"))
	if path == "" {
		return os.Stderr, func() {}
	}
	maxBytes := int64(envInt("LITEHARNESS_LOG_MAX_BYTES", 8<<20))
	writer, err := logging.New(path, maxBytes, envInt("LITEHARNESS_LOG_BACKUPS", 3))
	if err != nil {
		fmt.Fprintf(os.Stderr, "lite-harness-server: open log file %s: %v\n", path, err)
		return os.Stderr, func() {}
	}
	return writer, func() {
		_ = writer.Close()
	}
}

func envInt(name string, fallback int) int {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return fallback
	}
	return value
}

func logLine(w io.Writer, level, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	fmt.Fprintf(w, "%s %-5s %s\n",
		time.Now().Format("2006-01-02T15:04:05.000Z07:00"), level, message)
}

func traceMode() string {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LITEHARNESS_TRACE"))) {
	case "off":
		return "off"
	case "full":
		return "full"
	default:
		return "summary"
	}
}

func serverURL(address string) string {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return "http://" + address + "/"
	}
	switch host {
	case "", "0.0.0.0", "::":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/"
}

// pluginsDir 定位插件目录：优先取可执行文件旁的 plugins/（dist 布局），
// 否则用 CWD 的 plugins/。无 CLI flag，纯约定。
func pluginsDir() string {
	if exe, err := os.Executable(); err == nil {
		if side := filepath.Join(filepath.Dir(exe), "plugins"); isDir(side) {
			return side
		}
	}
	return "plugins"
}

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

// traceTo 打印 Host 边界上的 Frame。summary 模式跳过高频 chunk 帧。
func traceTo(w io.Writer, mode string) host.TraceFunc {
	if mode == "off" {
		return nil
	}
	return func(dir, name string, f *protocol.Frame) {
		if mode == "summary" && f.Method == "chunk" {
			return
		}
		payload := f.Payload
		if len(payload) > 200 {
			// Cut on a rune boundary: a raw byte cut can split a multi-byte
			// character and emit invalid UTF-8 into the log stream.
			truncated := payload[:200]
			for len(truncated) > 0 && !utf8.Valid(truncated) {
				truncated = truncated[:len(truncated)-1]
			}
			payload = append(append([]byte(nil), truncated...), []byte("…")...)
		}
		logLine(w, "TRACE", "[%s] %s id=%s type=%s cap=%s method=%s from=%s err=%s payload=%s",
			dir, name, f.ID, f.Type, f.Capability, f.Method, f.From, f.ErrorCode, payload)
	}
}
