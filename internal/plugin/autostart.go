package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// SaveAutostart edits the discovered package, never a path supplied by the browser.
func (d Discovery) SaveAutostart(enabled bool) error {
	path := filepath.Join(d.Dir, "plugin.json")
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("plugin.json must be a regular file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated, err := editAutostart(data, d.Manifest.Name, enabled)
	if err != nil {
		return err
	}
	if bytes.Equal(data, updated) {
		return nil
	}

	tmp, err := os.CreateTemp(d.Dir, ".plugin-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = tmp.Chmod(info.Mode().Perm()); err == nil {
		_, err = tmp.Write(updated)
	}
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), path)
}

// Locate the top-level value so unknown fields, formatting and any BOM survive.
func editAutostart(data []byte, name string, enabled bool) ([]byte, error) {
	body := bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return nil, err
	}
	if manifest.Name != name || name == "" {
		return nil, fmt.Errorf("manifest changed for %s, rescan plugins first", name)
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	open := int(dec.InputOffset())
	start, end := 0, 0
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		if strings.EqualFold(key.(string), "autostart") {
			if end != 0 {
				return nil, errors.New("duplicate autostart in plugin.json")
			}
			end = int(dec.InputOffset())
			start = end - len(value)
		}
	}
	replacement := strconv.FormatBool(enabled)
	if end == 0 {
		indent := body[open : open+bytes.IndexByte(body[open:], '"')]
		start, end = open, open
		replacement = string(indent) + `"autostart": ` + replacement + ","
	}
	out := append([]byte(nil), data[:len(data)-len(body)+start]...)
	out = append(out, replacement...)
	return append(out, body[end:]...), nil
}
