package main

import "testing"

func TestListenAddress(t *testing.T) {
	for input, want := range map[string]string{
		"":               "127.0.0.1:0",
		":8080":          "127.0.0.1:8080",
		"0.0.0.0:2345":   "127.0.0.1:2345",
		"localhost:0":    "127.0.0.1:0",
		"127.0.0.2:8888": "127.0.0.2:8888",
		"[::]:1234":      "[::1]:1234",
		"[::1]:1234":     "[::1]:1234",
	} {
		if got, err := listenAddress(input); err != nil || got != want {
			t.Errorf("listenAddress(%q) = %q, %v, want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"localhost", "localhost:", ":65536", "example.com:80", "192.168.1.1:2333", "127.0.0.1:80/path"} {
		if _, err := listenAddress(input); err == nil {
			t.Errorf("unexpectedly accepted %q", input)
		}
	}
}
