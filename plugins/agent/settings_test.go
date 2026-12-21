package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func TestSaveLoadAgentConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	want := config{
		MaxSteps:          42,
		ToolParallelism:   toolParallelismAuto,
		MaxParallelTools:  defaultMaxParallelTools,
		ParallelSafeTools: append([]string(nil), defaultParallelSafeTools...),
	}
	if err := saveConfig(path, want); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
	got, err := loadConfig(path)
	if err != nil {
		t.Fatalf("loadConfig: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("config = %+v, want %+v", got, want)
	}
}

func TestAgentSettingsHandlersAndRegistrations(t *testing.T) {
	oldDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer os.Chdir(oldDir)

	p := &plugin{sdk: pluginsdk.NewPlugin("agent"), cfg: defaultConfig(), turns: make(map[string]*activeTurn)}
	p.registerHandlers()
	registered := map[string]bool{}
	for _, item := range p.sdk.ListRegistered() {
		registered[item.Capability+"."+item.Method] = true
	}
	for _, key := range []string{"agent.settings.get", "agent.settings.save"} {
		if !registered[key] {
			t.Fatalf("missing registration %s", key)
		}
	}

	raw, err := p.handleSettingsSave(context.Background(), &pluginsdk.Request{
		Payload: json.RawMessage(`{"values":{"max_steps":42}}`),
	})
	if err != nil {
		t.Fatalf("settings.save: %v", err)
	}
	var saved settingsSaveResp
	if err := json.Unmarshal(raw, &saved); err != nil || !saved.Saved {
		t.Fatalf("save response = %s err = %v", raw, err)
	}
	raw, err = p.handleSettingsGet(context.Background(), &pluginsdk.Request{})
	if err != nil {
		t.Fatalf("settings.get: %v", err)
	}
	var got agentSettingsGetResp
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode get: %v", err)
	}
	if got.Values.MaxSteps != 42 {
		t.Fatalf("max_steps = %d, want 42", got.Values.MaxSteps)
	}
	if got.Values.ToolParallelism != toolParallelismAuto {
		t.Fatalf("tool_parallelism = %q, want %q", got.Values.ToolParallelism, toolParallelismAuto)
	}
	if got.Values.MaxParallelTools != defaultMaxParallelTools {
		t.Fatalf("max_parallel_tools = %d, want %d", got.Values.MaxParallelTools, defaultMaxParallelTools)
	}

	raw, err = p.handleSettingsSave(context.Background(), &pluginsdk.Request{
		Payload: json.RawMessage(`{"values":{"max_steps":42,"tool_parallelism":"serial","max_parallel_tools":2,"parallel_safe_tools":["file_read","subagent"]}}`),
	})
	if err != nil {
		t.Fatalf("settings.save parallel fields: %v", err)
	}
	raw, err = p.handleSettingsGet(context.Background(), &pluginsdk.Request{})
	if err != nil {
		t.Fatalf("settings.get: %v", err)
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("decode get: %v", err)
	}
	if got.Values.ToolParallelism != toolParallelismSerial || got.Values.MaxParallelTools != 2 {
		t.Fatalf("parallel settings = %+v", got.Values)
	}
	if !reflect.DeepEqual(got.Values.ParallelSafeTools, []string{"file_read", "subagent"}) {
		t.Fatalf("parallel_safe_tools = %v", got.Values.ParallelSafeTools)
	}
}

func TestAgentSettingsRejectsNonPositiveMaxSteps(t *testing.T) {
	p := &plugin{cfg: defaultConfig(), turns: make(map[string]*activeTurn)}
	_, err := p.handleSettingsSave(context.Background(), &pluginsdk.Request{
		Payload: json.RawMessage(`{"values":{"max_steps":0}}`),
	})
	if err == nil {
		t.Fatal("expected invalid max_steps error")
	}
}

func TestToolCheckpointSettings(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(agentConfigPath, []byte(`{"max_steps":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(agentConfigPath)
	if err != nil || cfg.RepeatSteps != 8 || cfg.RepeatErrors != 3 {
		t.Fatalf("old config: %+v, %v", cfg, err)
	}
	p := &plugin{cfg: cfg}
	save := func(body string) error {
		_, err := p.handleSettingsSave(t.Context(), &pluginsdk.Request{Payload: json.RawMessage(body)})
		return err
	}
	if err := save(`{"values":{"max_steps":42,"checkpoint_repeat_steps":0,"checkpoint_repeat_errors":5}}`); err != nil {
		t.Fatal(err)
	}
	if err := save(`{"values":{"max_steps":43}}`); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		`{"values":{"max_steps":42,"checkpoint_repeat_steps":-1}}`,
		`{"values":{"max_steps":42,"checkpoint_repeat_errors":-1}}`,
	} {
		if err := save(bad); err == nil {
			t.Fatal("accepted negative threshold")
		}
	}
	cfg, err = loadConfig(agentConfigPath)
	if err != nil || cfg.MaxSteps != 43 || cfg.RepeatSteps != 0 || cfg.RepeatErrors != 5 {
		t.Fatalf("saved config: %+v, %v", cfg, err)
	}
	raw, err := p.handleSettingsGet(t.Context(), &pluginsdk.Request{})
	var resp agentSettingsGetResp
	if err != nil || json.Unmarshal(raw, &resp) != nil || resp.Values.RepeatSteps == nil ||
		*resp.Values.RepeatSteps != 0 || resp.Values.RepeatErrors == nil || *resp.Values.RepeatErrors != 5 {
		t.Fatalf("settings.get: %s, %v", raw, err)
	}
}
