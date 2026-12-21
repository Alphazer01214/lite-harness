package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Alphazer01214/lite-harness/pluginsdk"
)

func probeAdvice(t *testing.T, p *plugin, in adviceRequest) adviceResponse {
	t.Helper()
	raw, err := p.handleAdvise(t.Context(), request(t, "advise", in))
	if err != nil {
		t.Fatal(err)
	}
	var out adviceResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "privateBody") {
		t.Fatal("leaked source")
	}
	return out
}

func waitWarm(t *testing.T, p *plugin) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for {
		p.mu.Lock()
		n := len(p.refreshing)
		p.mu.Unlock()
		if n == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("refresh did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}

func warmAdviceFixture(t *testing.T, p *plugin) *project {
	t.Helper()
	root, err := p.workspace(t.Context(), "", location{SessionID: "s-1"})
	if err != nil {
		t.Fatal(err)
	}
	pr, err := p.load(t.Context(), root, true)
	if err != nil {
		t.Fatal(err)
	}
	return pr
}

func TestAdviceColdDoesNotWaitOrExposeTool(t *testing.T) {
	root := goFixture(t, map[string]string{"main.go": "package demo\nfunc Run() { privateBody() }\n"})
	p := &plugin{client: &fakeCaller{workspace: root}}
	raw, err := p.handleInfo(t.Context(), nil)
	if err != nil || strings.Contains(string(raw), "advise") || strings.Count(string(raw), `"name":"code_`) != 2 {
		t.Fatalf("catalog %s (%v)", raw, err)
	}
	in := adviceRequest{location: location{SessionID: "s-1"}, Budget: 160, UserSeq: 1, Targets: []string{"Run"}}
	release, err := p.scans.Acquire(t.Context(), "analysis", 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	for i := 0; i < 4; i++ {
		raw, err := p.handleAdvise(ctx, request(t, "advise", in))
		if err != nil || !strings.Contains(string(raw), `"ready":false`) {
			release()
			t.Fatalf("cold response %s %v", raw, err)
		}
	}
	p.mu.Lock()
	count := len(p.refreshing)
	p.mu.Unlock()
	release()
	waitWarm(t, p)
	if count != 1 {
		t.Fatalf("got %d pending scans", count)
	}
	out := probeAdvice(t, p, in)
	if !out.Ready || len(out.Items) != 1 || out.Items[0].Symbol != ".#Run" || out.Items[0].Tokens <= 0 {
		t.Fatalf("ready %+v", out)
	}
	if !slices.Equal(p.client.(*fakeCaller).calls, []string{"session.info", "session.info", "session.info", "session.info", "session.info"}) {
		t.Fatal("unexpected nested calls")
	}
}

func TestAdviceDetectsChangesAndReread(t *testing.T) {
	const v1 = "package m\r\nfunc Score(n int) int { return n+1 }\r\n"
	const v2 = "package m\r\nfunc Score(n int) int { return n+2 }\r\n"
	const v3 = "package m\r\nfunc Score(n int, extra int) int { return n+extra }\r\n"
	root := goFixture(t, map[string]string{"score.go": v1, "caller.go": "package m\nfunc Run() int {return Score(1)}\n"})
	p := &plugin{client: &fakeCaller{workspace: root}}
	pr := warmAdviceFixture(t, p)
	read := observation{Seq: 3, Operation: "read", Path: "score.go", Start: 2, End: 2, SHA256: goSourceID([]byte(strings.SplitN(v1, "\n", 2)[1]))}
	in := adviceRequest{location: location{SessionID: "s-1"}, Budget: 160, UserSeq: 1, Targets: []string{"Score"}, Observations: []observation{read}}
	if out := probeAdvice(t, p, in); !out.Ready || len(out.Items) != 0 {
		t.Fatalf("already read: %+v", out)
	}
	again := read
	again.Seq = 5
	in.Observations = append(in.Observations, again)
	if out := probeAdvice(t, p, in); len(out.Items) != 1 || out.Items[0].Kind != "repeat_read" || out.Items[0].SourceSeq != 5 {
		t.Fatalf("repeat: %+v", out)
	}
	file := filepath.Join(root, read.Path)
	stat, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(v2), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(file, stat.ModTime(), stat.ModTime()); err != nil {
		t.Fatal(err)
	}
	if out := probeAdvice(t, p, in); out.Ready || len(out.Items) > 0 {
		t.Fatalf("stale graph: %+v", out)
	}
	waitWarm(t, p)
	if out := probeAdvice(t, p, in); !out.Ready || pr.Revision == out.Revision || len(out.Items) != 1 || out.Items[0].Kind != "stale_read" {
		t.Fatalf("body edit: %+v", out)
	}
	if err := os.WriteFile(file, []byte(v3), 0600); err != nil {
		t.Fatal(err)
	}
	write := observation{Seq: 7, Path: read.Path, Operation: "edit", SHA256: goSourceID([]byte(v3))}
	in.Observations = append(in.Observations, write)
	if out := probeAdvice(t, p, in); out.Ready {
		t.Fatalf("using old index: %+v", out)
	}
	waitWarm(t, p)
	out := probeAdvice(t, p, in)
	if !out.Ready || len(out.Items) != 2 || out.Items[0].Kind != "declaration_changed" || out.Items[1].Kind != "caller" || out.Items[1].Symbol != ".#Run" {
		t.Fatalf("signature: %+v", out)
	}
	reread := read
	reread.Seq = 9
	reread.SHA256 = goSourceID(readSpan([]byte(v3), 2, 2))
	in.Observations = append(in.Observations, reread)
	if out := probeAdvice(t, p, in); len(out.Items) > 0 {
		t.Fatalf("new read didn't retire old evidence: %+v", out)
	}
}

func TestAdviceRejectsInvalidEvidenceAndStaleHistory(t *testing.T) {
	root := goFixture(t, map[string]string{"demo.go": "package demo\nfunc Run() {}\n"})
	p := &plugin{client: &fakeCaller{workspace: root}}
	in := adviceRequest{location: location{SessionID: "s-1"}, Budget: 160, Targets: []string{"Run"}, UserSeq: 1}
	for _, path := range []string{"../main.go", "docs/progress/main.go", "C:/main.go", "dist/main.go", "README.md"} {
		in.Observations = []observation{{Seq: 4, Operation: "edit", Path: path}}
		if _, err := p.handleAdvise(t.Context(), request(t, "advise", in)); pluginsdk.Code(err) != "bad_arguments" {
			t.Fatalf("path %s: %v", path, err)
		}
	}
	in.Observations = nil
	in.Workspace = t.TempDir()
	if _, err := p.handleAdvise(t.Context(), request(t, "advise", in)); pluginsdk.Code(err) != "code_workspace_invalid" {
		t.Fatal(err)
	}
	in.Workspace = root
	in.HistoryID = "previous"
	if _, err := p.handleAdvise(t.Context(), request(t, "advise", in)); pluginsdk.Code(err) != "code_snapshot_expired" {
		t.Fatal(err)
	}
	in.HistoryID = ""
	p.cfg.Backend = "cgr"
	if out := probeAdvice(t, p, in); out.Ready || len(p.refreshing) > 0 {
		t.Fatal("external backend must remain opt-in")
	}
}

func TestConstantRoutesAndStableToolText(t *testing.T) {
	root := goFixture(t, map[string]string{
		"go.mod":           "module sample\n",
		"pluginsdk/lib.go": "package pluginsdk\ntype Plugin struct{}\nfunc (*Plugin) Register(a,b string,h func()){}\nfunc (*Plugin) Consume(a,b string,h func()){}\nfunc (*Plugin) Call(ctx int,a,b string){}\n",
		"main.go": `package main
import "sample/pluginsdk"
const capName = "code-" + "context"
const method = "explore"
func provide() {}
func consume() {}
func invoke() { p := &pluginsdk.Plugin{}; p.Call(0,capName,method) }
func setup() {
 p := &pluginsdk.Plugin{}
 p.Register(capName,method,provide)
 p.Consume(capName,method,consume)
}
`,
	})
	p := &plugin{client: &fakeCaller{workspace: root}}
	pr := warmAdviceFixture(t, p)
	first := pr.query("code-context.explore", false)
	for _, want := range []string{"consume .#consume [main.go:6-6]", "register .#provide [main.go:5-5]", "call .#invoke [main.go:7-7]"} {
		if !strings.Contains(first.Content, want) {
			t.Fatalf("missing %q in %q", want, first.Content)
		}
	}
	pr.Created = pr.Created.Add(-time.Second)
	if pr.query("code-context.explore", false).Content != first.Content || first.Meta["revision"] != pr.Revision {
		t.Fatal("unstable projection")
	}
	out := probeAdvice(t, p, adviceRequest{location: location{SessionID: "s-1"}, Targets: []string{"code-context.explore"}, Budget: 160, UserSeq: 1})
	if len(out.Items) != 3 || out.Items[0].Kind != "consume" || out.Items[1].Kind != "register" {
		t.Fatalf("%+v", out)
	}
}
