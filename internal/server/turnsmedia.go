package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // DecodeConfig of a start picture
	_ "image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/logmon"
	"github.com/quartermaster-labs/quartermaster/internal/process"
)

// Pictures and read-aloud inside the chat: the create_picture and read_aloud
// tools (advertised client-side in ui-svelte/src/lib/makeTools.ts), and the
// "direct" turn, which runs one of them without a chat model at all because the
// user picked the mode in the composer.
//
// Both go through quartermaster's own loopback like the chat rounds do, so the
// one scheduler decides what has to make room. Two consequences shape this file:
//
//   - The chat model usually has to leave the card for the picture model, so a
//     round that only made media ENDS the turn. Going back for a closing
//     sentence would load the chat model again just to say "here it is".
//   - The round before it left the chat model on hold (playgroundHoldMs). The
//     request carries the chat's X-Conversation-Id, and the scheduler does not
//     make a conversation wait behind its own hold. Anybody else's hold, and any
//     request in flight, is still respected.
//
// The client composes the picture request (steps, cfg, sampler per model live in
// playground/imageGen.ts); the server only fills in the prompt, the canvas and
// the start picture.

type turnPicture struct {
	Model string            `json:"model"`
	Name  string            `json:"name,omitempty"`  // shown to the user while waiting
	Body  map[string]any    `json:"body,omitempty"`  // /sdapi settings, without prompt or size
	Sizes map[string][2]int `json:"sizes,omitempty"` // shape -> width, height
	// Refs: the model reads a start picture as a reference (extra_images). Off =
	// it repaints it (img2img), at Denoise strength.
	Refs    bool    `json:"refs,omitempty"`
	Denoise float64 `json:"denoise,omitempty"`
	MaxDim  int     `json:"maxDim,omitempty"`
	// Last is the newest picture in the chat (a media ref or a data: URL), the
	// one change_last works on.
	Last string `json:"last,omitempty"`

	key string // API key for the loopback, resolved by handleTurnStart
}

type turnSpeech struct {
	Model        string `json:"model"`
	Name         string `json:"name,omitempty"`
	Voice        string `json:"voice,omitempty"`
	Instructions string `json:"instructions,omitempty"`

	key string
}

// turnDirect is one tool call the user made with a button instead of a model.
type turnDirect struct {
	Tool string          `json:"tool"`
	Args json.RawMessage `json:"args"`
}

const (
	maxMediaPerTurn  = 4
	maxPicturePrompt = 8 << 10
	maxSpeechText    = 20 << 10
	// speechChunk keeps each request on Kokoro's single-shot path; see
	// splitForSpeech in ui-svelte/src/lib/speechApi.ts for the arithmetic.
	speechChunk = 240
	// maxMediaReply bounds a picture or sound reply read into memory.
	maxMediaReply = 256 << 20
	// mediaDoneText is what the model reads as its own closing line after a turn
	// that ended on a picture or a sound: some chat templates refuse a user
	// message straight after a tool result.
	mediaDoneText = "Done, it is shown in the chat."
)

func isMediaTool(name string) bool { return name == "create_picture" || name == "read_aloud" }

func isMediaKind(kind string) bool { return kind == "picture" || kind == "speech" }

// --- live painting state ----------------------------------------------------

// paintState is the "paint" delta: a picture being made. Total 0 = not painting
// yet, and Wait says why.
type paintState struct {
	Prompt string `json:"prompt"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
	Left   int    `json:"left,omitempty"` // seconds, once a step has been timed
	Wait   string `json:"wait,omitempty"`
}

// setPaint publishes the picture in progress; nil clears it.
func (at *activeTurn) setPaint(p *paintState) {
	at.mu.Lock()
	defer at.mu.Unlock()
	if p == nil && at.paint == nil || p != nil && at.paint != nil && *p == *at.paint {
		return
	}
	at.paint = p
	at.fan(turnDelta{Kind: "paint", Data: mustJSON(p)})
}

// sdStepRe is sd-server's progress bar: "3/8 - 1.24s/it", or it/s when fast.
var sdStepRe = regexp.MustCompile(`(\d+)/(\d+)\s*-\s*([\d.]+)\s*(s/it|it/s)`)

// paintWatch turns sd-server's log into steps. It only sees output from after it
// was attached, so an earlier render's finished bar cannot be mistaken for this
// one's progress.
type paintWatch struct {
	mu    sync.Mutex
	tail  []byte
	steps map[int]bool // totals that belong to the sampler (the VAE prints bars too)
}

func (w *paintWatch) add(b []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tail = append(w.tail, b...)
	if len(w.tail) > 8<<10 {
		w.tail = append([]byte(nil), w.tail[len(w.tail)-(4<<10):]...)
	}
}

// read returns the newest sampler step and the seconds left; total 0 = none yet.
func (w *paintWatch) read() (done, total, left int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, m := range sdStepRe.FindAllSubmatch(w.tail, -1) {
		n, _ := strconv.Atoi(string(m[2]))
		if !w.steps[n] {
			continue
		}
		done, _ = strconv.Atoi(string(m[1]))
		total = n
		per, _ := strconv.ParseFloat(string(m[3]), 64)
		if string(m[4]) == "it/s" && per > 0 {
			per = 1 / per
		}
		left = int(math.Ceil(float64(total-done) * per))
	}
	return done, total, left
}

// --- waiting ------------------------------------------------------------------

// modelStateHooks are the reads of the running server the turn runner needs.
type modelStateHooks struct {
	state  func(model string) process.ProcessState
	logger func(model string) *logmon.Monitor
	// machine names a connected machine by its address here.
	machine func(slug string) string
}

// waitText says why a model that was asked for is not working yet.
func (tm *turnManager) waitText(model, name string) string {
	if name == "" {
		name = model
	}
	h := tm.hooks.Load()
	if h == nil {
		return "Getting " + name + " ready"
	}
	switch h.state(model) {
	case process.StateReady:
		return "Getting ready"
	case process.StateStarting:
		return "Loading " + name
	}
	// Not started: the scheduler is still waiting for the card.
	return "Waiting for the graphics card"
}

// every runs f at once and then twice a second until stop is called.
func every(f func()) (stop func()) {
	done := make(chan struct{})
	finished := make(chan struct{})
	f()
	go func() {
		defer close(finished)
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				f()
			}
		}
	}()
	return func() { close(done); <-finished }
}

// mediaPost sends one loopback request and returns the reply body.
func (tm *turnManager) mediaPost(ctx context.Context, path, chatID, key string, body map[string]any) ([]byte, error) {
	at, body := selfTarget(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(tm.pg.SelfBase, "/")+at+path, bytes.NewReader(mustJSON(body)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Conversation-Id", chatID) // see the file comment: passes this chat's own hold
	req.Header.Set("X-QM-Hold-Ms", "0")         // the next thing this chat needs is likely its chat model
	req.Header.Set("X-QM-Patience-Ms", strconv.Itoa(playgroundPatienceMs))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := tm.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return nil, errors.New("the model could not be started, or it stopped while working")
	default:
		snippet, _ := readLimited(resp.Body, 1<<10)
		return nil, fmt.Errorf("%s: %s", resp.Status, logSnip(string(snippet), 200))
	}
	out, err := io.ReadAll(io.LimitReader(resp.Body, maxMediaReply+1))
	if err != nil {
		return nil, err
	}
	if len(out) > maxMediaReply {
		return nil, errors.New("the reply was too large")
	}
	return out, nil
}

// --- pictures -----------------------------------------------------------------

type createPictureArgs struct {
	Prompt     string `json:"prompt"`
	Shape      string `json:"shape"`
	ChangeLast bool   `json:"change_last"`
}

// mediaArgText pulls the prompt or text out of a media call for its label.
func mediaArgText(args string) string {
	var a struct {
		Prompt string `json:"prompt"`
		Text   string `json:"text"`
	}
	_ = json.Unmarshal([]byte(args), &a)
	return strings.TrimSpace(firstNonEmpty(a.Prompt, a.Text))
}

// dispatchMedia runs one create_picture or read_aloud call: the card's label,
// the result for the model, and the file, nil when nothing was made.
func (tm *turnManager) dispatchMedia(ctx context.Context, at *activeTurn, start turnStart, tc toolCall, made int) (kind, label, result string, file *turnFile) {
	kind = "picture"
	if tc.Name == "read_aloud" {
		kind = "speech"
	}
	label = mediaArgText(tc.Args)
	if at.user == "" {
		return kind, label, "Nothing can be made in this turn (no signed-in user).", nil
	}
	if made >= maxMediaPerTurn {
		return kind, label, fmt.Sprintf("Limit reached (%d per turn). Answer with what was already made.", maxMediaPerTurn), nil
	}
	if kind == "speech" {
		result, file = tm.readAloud(ctx, at, start.Speech, label)
	} else {
		result, file = tm.createPicture(ctx, at, start.Picture, tc.Args)
	}
	return kind, label, result, file
}

func (tm *turnManager) createPicture(ctx context.Context, at *activeTurn, p *turnPicture, args string) (string, *turnFile) {
	if p == nil || p.Model == "" {
		return "No picture model is installed, so no picture can be made.", nil
	}
	var a createPictureArgs
	if err := json.Unmarshal([]byte(args), &a); err != nil || strings.TrimSpace(a.Prompt) == "" {
		return `create_picture needs a JSON object like {"prompt":"a red bicycle by a canal, morning light","shape":"square"}.`, nil
	}
	if len(a.Prompt) > maxPicturePrompt {
		return "That description is too long. Shorten it.", nil
	}
	body := map[string]any{}
	for k, v := range p.Body {
		body[k] = v
	}
	size, ok := p.Sizes[a.Shape]
	if !ok {
		a.Shape = "square"
		if size, ok = p.Sizes[a.Shape]; !ok {
			size = [2]int{1024, 1024}
		}
	}
	path := "/sdapi/v1/txt2img"
	steps := map[int]bool{}
	n, _ := body["steps"].(float64)
	steps[int(n)] = true
	if a.ChangeLast {
		src, err := tm.pg.mediaBytes(at.user, p.Last)
		if err != nil {
			return "There is no earlier picture in this chat to change. Call create_picture without change_last and describe the whole picture.", nil
		}
		b64 := base64.StdEncoding.EncodeToString(src)
		// Keep the picture's own shape: asking for a change is not asking for a
		// different canvas.
		if cfg, _, err := image.DecodeConfig(bytes.NewReader(src)); err == nil {
			size = fitCanvas(cfg.Width, cfg.Height, p.MaxDim)
			a.Shape = ""
		}
		if p.Refs {
			body["extra_images"] = []string{b64}
		} else {
			path = "/sdapi/v1/img2img"
			body["init_images"] = []string{b64}
			body["denoising_strength"] = p.Denoise
			// sd-server runs only the part of the schedule the strength covers.
			part := int(n * p.Denoise)
			steps[part], steps[part+1] = true, true
		}
	}
	delete(steps, 0)
	body["model"], body["prompt"], body["width"], body["height"] = p.Model, a.Prompt, size[0], size[1]

	watch := &paintWatch{steps: steps}
	if h := tm.hooks.Load(); h != nil {
		if lg := h.logger(p.Model); lg != nil {
			defer lg.OnLogData(watch.add)()
		}
	}
	at.setBusy("")
	stop := every(func() {
		st := &paintState{Prompt: a.Prompt, Width: size[0], Height: size[1]}
		if st.Done, st.Total, st.Left = watch.read(); st.Total == 0 {
			st.Wait = tm.waitText(p.Model, p.Name)
		}
		at.setPaint(st)
	})
	began := time.Now()
	out, err := tm.mediaPost(ctx, path, at.chatID, p.key, body)
	stop()
	defer at.setPaint(nil)
	if err != nil {
		return "Could not make the picture: " + err.Error(), nil
	}
	var reply struct {
		Images []string `json:"images"`
	}
	if json.Unmarshal(out, &reply) != nil || len(reply.Images) == 0 {
		return "Could not make the picture: the model returned none.", nil
	}
	b64 := reply.Images[0]
	if i := strings.Index(b64, ";base64,"); i >= 0 {
		b64 = b64[i+len(";base64,"):]
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(data) == 0 {
		return "Could not make the picture: the model returned something unreadable.", nil
	}
	mime := http.DetectContentType(data)
	if mediaKind(mime) != "image" {
		return "Could not make the picture: the model returned something unreadable.", nil
	}
	ref, err := tm.pg.storeMedia(at.user, "image", data, mimeExt(mime))
	if err != nil {
		return "Could not save the picture: " + err.Error(), nil
	}
	p.Last = ref
	return "The picture was made and the user sees it in the chat. Do not describe it again.", &turnFile{
		Name: "picture." + mimeExt(mime), URL: ref, Format: mimeExt(mime), Mime: mime, Size: len(data),
		Width: size[0], Height: size[1], Shape: a.Shape, Model: p.Model, Seconds: math.Round(time.Since(began).Seconds()*10) / 10,
	}
}

// fitCanvas scales a source to at most maxDim on its long edge and snaps both
// edges to 64, the grid reference-edit models need (off it they redraw the whole
// frame). Mirrors imgDims in ImageInterface.svelte.
func fitCanvas(w, h, maxDim int) [2]int {
	if maxDim <= 0 {
		maxDim = 1536
	}
	s := 1.0
	if long := max(w, h); long > maxDim {
		s = float64(maxDim) / float64(long)
	}
	snap := func(n int) int { return max(64, int(math.Round(float64(n)*s/64))*64) }
	return [2]int{snap(w), snap(h)}
}

// --- read aloud ---------------------------------------------------------------

func (tm *turnManager) readAloud(ctx context.Context, at *activeTurn, sp *turnSpeech, text string) (string, *turnFile) {
	if sp == nil || sp.Model == "" {
		return "No voice model is installed, so nothing can be read aloud.", nil
	}
	if text == "" {
		return `read_aloud needs a JSON object like {"text":"Good morning."}.`, nil
	}
	if len(text) > maxSpeechText {
		return fmt.Sprintf("That text is too long to read aloud in one go (%d KB, the limit is %d KB).", len(text)>>10, maxSpeechText>>10), nil
	}
	chunks := splitSpeech(text, speechChunk)
	var parts []wavInfo
	var whole []byte
	defer at.setBusy("")
	for i, c := range chunks {
		stop := every(func() {
			label := "Reading aloud"
			if len(chunks) > 1 {
				label = fmt.Sprintf("Reading aloud, part %d of %d", i+1, len(chunks))
			}
			if h := tm.hooks.Load(); h != nil && h.state(sp.Model) != process.StateReady {
				label = tm.waitText(sp.Model, sp.Name)
			}
			at.setBusy(label)
		})
		body := map[string]any{"model": sp.Model, "input": c, "voice": sp.Voice, "response_format": "wav"}
		if sp.Instructions != "" {
			body["instructions"] = sp.Instructions
		}
		out, err := tm.mediaPost(ctx, "/v1/audio/speech", at.chatID, sp.key, body)
		if err != nil && ctx.Err() == nil && strings.Contains(err.Error(), "empty response") {
			// tts.cpp now and then answers with another task's stale result; a
			// second try draws a new task id (speechApi.ts, STALE_RESPONSE).
			out, err = tm.mediaPost(ctx, "/v1/audio/speech", at.chatID, sp.key, body)
		}
		stop()
		if err != nil {
			return "Could not read that aloud: " + err.Error(), nil
		}
		info, err := parseWAV(out)
		if err != nil {
			return "Could not read that aloud: " + err.Error(), nil
		}
		parts, whole = append(parts, info), out
	}
	if len(parts) > 1 {
		var err error
		if whole, err = joinWAV(parts); err != nil {
			return "Could not read that aloud: " + err.Error(), nil
		}
	}
	secs := 0.0
	for _, w := range parts {
		if rate := w.sampleRate * w.channels * w.bitsPerSample / 8; rate > 0 {
			secs += float64(len(w.data)) / float64(rate)
		}
	}
	ref, err := tm.pg.storeMedia(at.user, "audio", whole, "wav")
	if err != nil {
		return "Could not save the recording: " + err.Error(), nil
	}
	return "It was read aloud and the user can play it in the chat. Do not repeat the text.", &turnFile{
		Name: "speech.wav", URL: ref, Format: "wav", Mime: "audio/wav", Size: len(whole),
		Model: sp.Model, Voice: sp.Voice, Seconds: math.Round(secs*10) / 10,
	}
}

// splitSpeech cuts text at sentence ends into pieces of at most limit runes,
// falling back to commas and spaces, then to a hard cut.
func splitSpeech(text string, limit int) []string {
	var out []string
	rest := []rune(strings.Join(strings.Fields(text), " "))
	for len(rest) > limit {
		cut := 0
		for _, set := range []string{".!?…。！？", ",;:", " "} {
			for i := limit - 1; i > limit/4; i-- {
				// A sentence end counts only before a space: "3.5" is not one.
				if strings.ContainsRune(set, rest[i]) && (set == " " || i+1 >= len(rest) || rest[i+1] == ' ' || rest[i] > 0x2fff) {
					cut = i + 1
					break
				}
			}
			if cut > 0 {
				break
			}
		}
		if cut == 0 {
			cut = limit
		}
		out = append(out, strings.TrimSpace(string(rest[:cut])))
		rest = []rune(strings.TrimSpace(string(rest[cut:])))
	}
	if len(rest) > 0 {
		out = append(out, string(rest))
	}
	return out
}

// joinWAV puts clips of one format after each other.
func joinWAV(parts []wavInfo) ([]byte, error) {
	f := parts[0]
	var data []byte
	for _, p := range parts {
		if p.format != f.format || p.channels != f.channels || p.sampleRate != f.sampleRate || p.bitsPerSample != f.bitsPerSample {
			return nil, errors.New("the parts came back in different sound formats")
		}
		data = append(data, p.data...)
	}
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	w(uint32(36 + len(data)))
	b.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(f.format))
	w(uint16(f.channels))
	w(uint32(f.sampleRate))
	w(uint32(f.sampleRate * f.channels * f.bitsPerSample / 8))
	w(uint16(f.channels * f.bitsPerSample / 8))
	w(uint16(f.bitsPerSample))
	b.WriteString("data")
	w(uint32(len(data)))
	b.Write(data)
	return b.Bytes(), nil
}

// --- direct turns -------------------------------------------------------------

// runDirect is a whole turn that is one media call: no chat model is involved.
func (tm *turnManager) runDirect(ctx context.Context, at *activeTurn, start turnStart) error {
	tc := toolCall{Name: start.Direct.Tool, Args: string(start.Direct.Args)}
	if !isMediaTool(tc.Name) {
		return fmt.Errorf("unknown tool %q", tc.Name)
	}
	began := time.Now()
	kind, label, result, file := tm.dispatchMedia(ctx, at, start, tc, 0)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	tm.logToolCall(tc.Name, label, result, time.Since(began))
	if file == nil {
		return errors.New(result)
	}
	at.appendSearch(turnSearch{Query: label, Results: result, Kind: kind, File: file}, nil)
	return nil
}

// --- media files ----------------------------------------------------------------

// mediaBytes reads a picture the client named: a data: URL, or one of the user's
// own media refs.
func (p *Playground) mediaBytes(user, ref string) ([]byte, error) {
	if i := strings.Index(ref, ";base64,"); i >= 0 && strings.HasPrefix(ref, "data:image/") {
		return base64.StdEncoding.DecodeString(ref[i+len(";base64,"):])
	}
	m := mediaRefRe.FindStringSubmatch(ref)
	if m == nil || m[0] != ref || m[1] != "image" || !pgUserRe.MatchString(user) {
		return nil, errors.New("not a picture of this chat")
	}
	// The pattern already rules out "/" and ".."; opening inside the folder also
	// refuses a link that leads out of it.
	f, err := os.OpenInRoot(p.mediaDir(user), filepath.Join(m[1], m[2]+"."+m[3]))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// dropSearchFiles takes the file cards out of a replayed history. Their media
// refs would otherwise be inlined as megabytes of base64 (inlineMedia works on
// raw bytes) for a field no model reads.
func dropSearchFiles(raw json.RawMessage) json.RawMessage {
	if !bytes.Contains(raw, []byte(`"searches"`)) || !bytes.Contains(raw, []byte(`/api/media/`)) {
		return raw
	}
	var msgs []map[string]json.RawMessage
	if json.Unmarshal(raw, &msgs) != nil {
		return raw
	}
	for _, m := range msgs {
		var ss []map[string]json.RawMessage
		if len(m["searches"]) == 0 || json.Unmarshal(m["searches"], &ss) != nil {
			continue
		}
		for _, s := range ss {
			delete(s, "file")
		}
		m["searches"] = mustJSON(ss)
	}
	return mustJSON(msgs)
}
