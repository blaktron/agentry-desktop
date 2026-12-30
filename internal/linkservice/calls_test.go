package linkservice

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// endingServer launches installed servers that count the calls they get
// and, while silent, end at a call without answering it.
type endingServer struct {
	mu       sync.Mutex
	silent   bool
	started  int
	received []string
	stop     []func()
}

func (e *endingServer) launch(ctx context.Context, _ LaunchSpec) (Session, error) {
	cr, sw := io.Pipe()
	sr, cw := io.Pipe()
	end := func() { _, _ = sr.Close(), sw.Close() }
	e.mu.Lock()
	e.started++
	e.stop = append(e.stop, end)
	e.mu.Unlock()
	go func() {
		defer end()
		sc := bufio.NewScanner(sr)
		for sc.Scan() {
			var m message
			if json.Unmarshal(sc.Bytes(), &m) != nil || len(m.ID) == 0 {
				continue
			}
			result := `{"supportedVersions":["` + ModernVersion + `"]}`
			switch m.Method {
			case "tools/list":
				result = `{"tools":[{"name":"execute_blender_code"},{"name":"get_scene_info"}]}`
			case "tools/call":
				e.mu.Lock()
				e.received = append(e.received, string(m.Params))
				silent := e.silent
				e.mu.Unlock()
				if silent {
					return
				}
				result = `{"content":[{"type":"text","text":"done"}]}`
			}
			if _, err := io.WriteString(sw, `{"jsonrpc":"2.0","id":`+string(m.ID)+`,"result":`+result+"}\n"); err != nil {
				return
			}
		}
	}()
	conn := newRPCConn(cr, cw)
	m := &mcp{t: conn}
	if err := m.negotiate(ctx, stdioProbe(conn)); err != nil {
		return nil, err
	}
	return &pipeSess{m: m, w: cw}, nil
}

func (e *endingServer) setSilent(on bool) {
	e.mu.Lock()
	e.silent = on
	e.mu.Unlock()
}

// endAll ends every server started so far, as a crash between calls does.
func (e *endingServer) endAll() {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, end := range e.stop {
		end()
	}
}

func (e *endingServer) counts() (started, received int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.started, len(e.received)
}

func newEndingRig(t *testing.T) (*rig, *endingServer) {
	t.Helper()
	r, e := newRig(t), &endingServer{}
	r.s.opt.Launch = e.launch
	return r, e
}

// A call is sent to an installed server once: when the server ends with the
// call in hand, the answer says the call may have run, and nothing makes it
// again. The next call starts the server and is asked about like any other.
func TestACallIsSentToAnInstalledServerOnce(t *testing.T) {
	r, e := newEndingRig(t)
	b := bindBlender(t, r, "execute_blender_code", "get_scene_info")
	r.setAnswer(ExecAllowOnce)
	e.setSilent(true)
	text, ref := call(r, b.Token, "blender", "execute_blender_code", `{"code":"save()"}`)
	if ref != nil || !strings.Contains(text, "may have run") {
		t.Errorf("the answer: %q %+v", text, ref)
	}
	if _, received := e.counts(); received != 1 || len(r.questions()) != 1 {
		t.Fatalf("one agreed call reached the server %d times, after %d questions", received, len(r.questions()))
	}

	e.setSilent(false)
	if text, ref := call(r, b.Token, "blender", "execute_blender_code", `{"code":"save()"}`); ref != nil || text != "done" {
		t.Errorf("the next call: %q %+v", text, ref)
	}
	if started, received := e.counts(); started != 2 || received != 2 || len(r.questions()) != 2 {
		t.Errorf("after the next call: %d servers started, %d calls received, %d questions", started, received, len(r.questions()))
	}
}

// A server that ended between calls is started again and gets the call,
// once, with nothing said to the agent; calls that find it ended together
// share one new server.
func TestACallStartsAServerThatHadEnded(t *testing.T) {
	r, e := newEndingRig(t)
	b := bindBlender(t, r, "get_scene_info")
	e.endAll()
	const calls = 3
	var wg sync.WaitGroup
	for range calls {
		wg.Go(func() {
			if text, ref := call(r, b.Token, "blender", "get_scene_info", `{}`); ref != nil || text != "done" {
				t.Errorf("a call after the server ended: %q %+v", text, ref)
			}
		})
	}
	wg.Wait()
	if started, received := e.counts(); started != 2 || received != calls {
		t.Errorf("%d servers started and %d calls received, want 2 and %d", started, received, calls)
	}
}

// An answer that arrives as the server ends is the call's answer.
func TestAnAnswerSentAsTheServerEndsCounts(t *testing.T) {
	for range 200 {
		cr, sw := io.Pipe()
		sr, cw := io.Pipe()
		conn := newRPCConn(cr, cw)
		go func() {
			sc := bufio.NewScanner(sr)
			sc.Scan()
			_, _ = io.WriteString(sw, `{"jsonrpc":"2.0","id":1,"result":{"ok":true}}`+"\n")
			_ = sw.Close()
		}()
		if res, err := conn.call(context.Background(), "tools/call", nil); err != nil || string(res) != `{"ok":true}` {
			t.Fatalf("the answer: %s %v", res, err)
		}
	}
}

// What a failed HTTP request says of itself: one that reached no server was
// not carried out, and one whose answer never came may have been. Neither
// is made again.
func TestAnHTTPCallIsPostedOnce(t *testing.T) {
	var mu sync.Mutex
	posts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m message
		_ = json.NewDecoder(r.Body).Decode(&m)
		if m.Method != "tools/call" {
			_, _ = io.WriteString(w, `{"jsonrpc":"2.0","id":`+string(m.ID)+`,"result":{"tools":[]}}`)
			return
		}
		mu.Lock()
		posts++
		first := posts == 1
		mu.Unlock()
		if first {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, ": working\n\n")
			return
		}
		panic(http.ErrAbortHandler)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := dialHTTP(ctx, srv.URL+"/mcp")
	if err != nil {
		t.Fatal(err)
	}
	bs := &boundServer{sess: s}
	for i, what := range []string{"a stream with no response", "a dropped connection"} {
		if _, err := bs.call(ctx, nil, "call_tool", nil); err == nil || !strings.Contains(err.Error(), "may have run") {
			t.Errorf("%s: %v", what, err)
		}
		mu.Lock()
		if posts != i+1 {
			t.Errorf("%s: posted %d times, want %d", what, posts, i+1)
		}
		mu.Unlock()
	}
	srv.Close()
	if _, err := bs.call(ctx, nil, "call_tool", nil); err == nil || errors.Is(err, errNoAnswer) || strings.Contains(err.Error(), "may have run") {
		t.Errorf("a call that reached no server: %v", err)
	}
}
