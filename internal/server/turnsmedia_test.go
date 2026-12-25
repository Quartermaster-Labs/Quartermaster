package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/process"

	"github.com/quartermaster-labs/quartermaster/internal/logmon"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func testWAV(samples int) []byte {
	out, _ := joinWAV([]wavInfo{{format: wavFormatPCM, channels: 1, sampleRate: 1000, bitsPerSample: 16, data: make([]byte, samples*2)}})
	return out
}

type mediaCall struct {
	path string
	conv string
	body map[string]any
}

// mediaUpstream stands in for the inference routes: a chat model that answers
// with the given tool calls once, a picture model and a voice.
func mediaUpstream(t *testing.T, tm *turnManager, toolCalls ...string) *[]mediaCall {
	t.Helper()
	var mu sync.Mutex
	var calls []mediaCall
	pic := base64.StdEncoding.EncodeToString(testPNG(t, 640, 320))
	rounds := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, mediaCall{r.URL.Path, r.Header.Get("X-Conversation-Id"), body})
		switch r.URL.Path {
		case "/sdapi/v1/txt2img", "/sdapi/v1/img2img":
			if strings.Contains(fmt.Sprint(body["prompt"]), "crash") {
				http.Error(w, "gone", http.StatusBadGateway)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"images": []string{pic}})
		case "/v1/audio/speech":
			_, _ = w.Write(testWAV(500))
		default:
			w.Header().Set("Content-Type", "text/event-stream")
			if rounds < len(toolCalls) {
				fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":%s},"finish_reason":"tool_calls"}]}`+"\n\n", toolCalls[rounds])
			} else {
				fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"a closing line"},"finish_reason":"stop"}]}`+"\n\n")
			}
			rounds++
			fmt.Fprint(w, "data: [DONE]\n\n")
		}
	}))
	t.Cleanup(srv.Close)
	tm.pg.SelfBase = srv.URL
	return &calls
}

func call(id, name string, args map[string]any) string {
	return string(mustJSON([]map[string]any{{"index": 0, "id": id, "function": map[string]any{"name": name, "arguments": string(mustJSON(args))}}}))
}

func mediaStart() turnStart {
	return turnStart{
		ChatID: "c1", Model: "chat",
		Messages: json.RawMessage(`[{"role":"user","content":"a fox"}]`),
		Picture:  &turnPicture{Model: "pic", Body: map[string]any{"steps": 8.0, "cfg_scale": 1.0}, Sizes: map[string][2]int{"square": {1024, 1024}, "wide": {1344, 768}}, Denoise: 0.5},
		Speech:   &turnSpeech{Model: "voice", Voice: "af_bella"},
	}
}

func runMediaTurn(t *testing.T, tm *turnManager, start turnStart) map[string]any {
	t.Helper()
	seedChats(t, tm.pg, "u", []map[string]any{{"id": "c1", "messages": []any{map[string]any{"role": "user", "content": "a fox"}}}})
	at := &activeTurn{user: "u", chatID: "c1"}
	tm.active["u"] = at
	tm.run(context.Background(), "u", at, start)
	msgs := readChats(t, tm.pg, "u")[0]["messages"].([]any)
	return msgs[len(msgs)-1].(map[string]any)
}

func lastFile(t *testing.T, msg map[string]any) (kind string, file map[string]any) {
	t.Helper()
	ss, _ := msg["searches"].([]any)
	if len(ss) == 0 {
		t.Fatalf("no card on the message: %v", msg)
	}
	s := ss[len(ss)-1].(map[string]any)
	file, _ = s["file"].(map[string]any)
	return s["kind"].(string), file
}

// The composer's Picture mode: no chat model, the picture lands in the chat.
func TestDirectPictureTurn(t *testing.T) {
	tm := newTurnTestManager(t)
	calls := mediaUpstream(t, tm)
	start := mediaStart()
	start.Tools = json.RawMessage(`[]`)
	start.Direct = &turnDirect{Tool: "create_picture", Args: json.RawMessage(`{"prompt":"a fox","shape":"wide"}`)}
	kind, file := lastFile(t, runMediaTurn(t, tm, start))

	if len(*calls) != 1 || (*calls)[0].path != "/sdapi/v1/txt2img" {
		t.Fatalf("calls=%+v, want one txt2img and no chat round", *calls)
	}
	c := (*calls)[0]
	if c.body["model"] != "pic" || c.body["prompt"] != "a fox" || c.body["width"] != 1344.0 || c.body["height"] != 768.0 || c.body["steps"] != 8.0 {
		t.Errorf("body=%v", c.body)
	}
	if c.conv != "c1" {
		t.Errorf("X-Conversation-Id=%q: without it the chat waits behind its own hold", c.conv)
	}
	if kind != "picture" || file["shape"] != "wide" {
		t.Errorf("kind=%s file=%v", kind, file)
	}
	if _, err := tm.pg.mediaBytes("u", file["url"].(string)); err != nil {
		t.Errorf("stored picture cannot be read back: %v", err)
	}
}

func TestDirectPictureTurn_FailureIsShown(t *testing.T) {
	tm := newTurnTestManager(t)
	mediaUpstream(t, tm)
	start := mediaStart()
	start.Direct = &turnDirect{Tool: "create_picture", Args: json.RawMessage(`{"prompt":"crash"}`)}
	msg := runMediaTurn(t, tm, start)
	if !strings.Contains(msg["content"].(string), "**Error:** Could not make the picture") {
		t.Errorf("content=%q", msg["content"])
	}
}

// A round that only made a picture ends the turn: going back for a closing line
// would load the chat model again. One that also searched must go on.
func TestPictureToolEndsTheTurn(t *testing.T) {
	tm := newTurnTestManager(t)
	calls := mediaUpstream(t, tm, call("1", "create_picture", map[string]any{"prompt": "a fox"}))
	start := mediaStart()
	start.Tools = json.RawMessage(`[{"type":"function","function":{"name":"create_picture"}}]`)
	msg := runMediaTurn(t, tm, start)
	if len(*calls) != 2 {
		t.Fatalf("%d requests, want the chat round and the picture", len(*calls))
	}
	if msg["content"] != "" {
		t.Errorf("content=%q", msg["content"])
	}

	// The next message replays the call with a closing line, so the template
	// never sees a user message straight after a tool result.
	hist := json.RawMessage(mustJSON([]any{map[string]any{"role": "user", "content": "a fox"}, msg}))
	var base []json.RawMessage
	if err := json.Unmarshal(dropSearchFiles(hist), &base); err != nil {
		t.Fatal(err)
	}
	for name, lookup := range map[string]func([]turnSearch) *turnRecord{"recorded": tm.replayLookup("c1"), "rebuilt": nil} {
		out := replayToolCalls(base, lookup)
		if len(out) != 4 || !strings.Contains(string(out[1]), "create_picture") || !strings.Contains(string(out[3]), mediaDoneText) {
			t.Errorf("%s replay = %s", name, out)
		}
	}
	if strings.Contains(string(base[1]), "/api/media/") {
		t.Error("the file card is still in the history; inlineMedia would expand it")
	}
}

func TestPictureToolFailureGoesBackToTheModel(t *testing.T) {
	tm := newTurnTestManager(t)
	mediaUpstream(t, tm, call("1", "create_picture", map[string]any{"prompt": "crash"}))
	start := mediaStart()
	start.Tools = json.RawMessage(`[{"type":"function","function":{"name":"create_picture"}}]`)
	if msg := runMediaTurn(t, tm, start); msg["content"] != "a closing line" {
		t.Errorf("content=%q", msg["content"])
	}
}

func TestChangeLastPicture(t *testing.T) {
	for _, refs := range []bool{true, false} {
		tm := newTurnTestManager(t)
		calls := mediaUpstream(t, tm)
		ref, err := tm.pg.storeMedia("u", "image", testPNG(t, 1000, 500), "png")
		if err != nil {
			t.Fatal(err)
		}
		start := mediaStart()
		start.Picture.Refs, start.Picture.Last = refs, ref
		start.Direct = &turnDirect{Tool: "create_picture", Args: json.RawMessage(`{"prompt":"at night","change_last":true}`)}
		runMediaTurn(t, tm, start)
		c := (*calls)[0]
		want, field := "/sdapi/v1/img2img", "init_images"
		if refs {
			want, field = "/sdapi/v1/txt2img", "extra_images"
		}
		if c.path != want || c.body[field] == nil {
			t.Errorf("refs=%v: path=%s, %s present=%v", refs, c.path, field, c.body[field] != nil)
		}
		if c.body["width"] != 1024.0 || c.body["height"] != 512.0 {
			t.Errorf("canvas %vx%v does not keep the picture's shape", c.body["width"], c.body["height"])
		}
	}
}

func TestMediaBytes_OnlyOwnPictures(t *testing.T) {
	p := &Playground{DataDir: t.TempDir()}
	secret := filepath.Join(p.DataDir, "secret.png")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"", secret, "/api/media/image/../../secret.png", "/api/media/audio/ab.wav", "http://x/api/media/image/ab.png", "../secret.png"} {
		if b, err := p.mediaBytes("u", ref); err == nil {
			t.Errorf("mediaBytes(%q) = %d bytes, want a refusal", ref, len(b))
		}
	}
}

func TestReadAloud_JoinsTheParts(t *testing.T) {
	tm := newTurnTestManager(t)
	calls := mediaUpstream(t, tm)
	start := mediaStart()
	text := strings.Repeat("This is one sentence of the text. ", 12)
	start.Direct = &turnDirect{Tool: "read_aloud", Args: mustJSON(map[string]string{"text": text})}
	kind, file := lastFile(t, runMediaTurn(t, tm, start))
	n := len(*calls)
	if n < 2 {
		t.Fatalf("%d requests, want the text in parts", n)
	}
	if (*calls)[0].body["voice"] != "af_bella" {
		t.Errorf("body=%v", (*calls)[0].body)
	}
	if kind != "speech" || file["seconds"] != 0.5*float64(n) {
		t.Errorf("kind=%s seconds=%v, want %v", kind, file["seconds"], 0.5*float64(n))
	}
}

func TestSplitSpeech(t *testing.T) {
	text := "Version 3.5 is out. " + strings.Repeat("word ", 100) + "end. " + strings.Repeat("x", 600)
	parts := splitSpeech(text, 240)
	for _, p := range parts {
		if n := len([]rune(p)); n == 0 || n > 240 {
			t.Errorf("part of %d runes", n)
		}
	}
	squash := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	if squash(strings.Join(parts, "")) != squash(text) {
		t.Error("text was lost or changed")
	}
	if got := splitSpeech("It costs 3.5 euro. Good.", 20); got[0] != "It costs 3.5 euro." {
		t.Errorf("got %q", got)
	}
}

func TestJoinWAV_RefusesMixedFormats(t *testing.T) {
	a := wavInfo{format: 1, channels: 1, sampleRate: 24000, bitsPerSample: 16}
	b := a
	b.sampleRate = 48000
	if _, err := joinWAV([]wavInfo{a, b}); err == nil {
		t.Error("two rates joined into one file")
	}
	out := testWAV(10)
	if got := binary.LittleEndian.Uint32(out[40:]); got != 20 {
		t.Errorf("data size %d", got)
	}
}

func TestPaintWatch(t *testing.T) {
	w := &paintWatch{steps: map[int]bool{8: true}}
	w.add([]byte("  |====| 4/4 - 0.10s/it\r")) // a VAE tile bar
	if _, total, _ := w.read(); total != 0 {
		t.Error("the VAE's bar was read as painting")
	}
	w.add([]byte("  |==>  | 2/8 - 1.50s/it\r"))
	w.add([]byte("  |===> | 3/8 - 1.50s/it\r"))
	if d, n, left := w.read(); d != 3 || n != 8 || left != 8 {
		t.Errorf("got %d/%d, %ds left", d, n, left)
	}
	w.add([]byte("  |====>| 4/8 - 2.00it/s\r"))
	if _, _, left := w.read(); left != 2 {
		t.Errorf("it/s read as s/it: %ds left", left)
	}
}

func TestWaitText(t *testing.T) {
	tm := newTurnTestManager(t)
	st := process.ProcessState("")
	tm.hooks.Store(&modelStateHooks{state: func(string) process.ProcessState { return st }, logger: func(string) *logmon.Monitor { return nil }})
	if got := tm.waitText("m", "Krea"); got != "Waiting for the graphics card" {
		t.Error(got)
	}
	st = process.StateStarting
	if got := tm.waitText("m", "Krea"); got != "Loading Krea" {
		t.Error(got)
	}
}
