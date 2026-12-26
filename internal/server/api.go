package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/event"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// apiUnloadTimeout is used by the API endpoints to stop processes
const apiUnloadTimeout = 10 * time.Second

// modelRecord is one entry in the OpenAI-compatible /v1/models listing.
type modelRecord struct {
	ID                  string         `json:"id"`
	Object              string         `json:"object"`
	Created             int64          `json:"created"`
	OwnedBy             string         `json:"owned_by"`
	Name                string         `json:"name,omitempty"`
	Description         string         `json:"description,omitempty"`
	Architecture        map[string]any `json:"architecture,omitempty"`
	Capabilities        map[string]any `json:"capabilities,omitempty"`
	SupportedParameters []string       `json:"supported_parameters,omitempty"`
	ContextLength       int            `json:"context_length,omitempty"`
	Meta                map[string]any `json:"meta,omitempty"`
}

// cappedMetadataKeys are top-level /v1/models fields produced by the
// capabilities renderer. If a model's metadata block defines any of these
// keys, the renderer's values win and the metadata keys are dropped.
var cappedMetadataKeys = map[string]struct{}{
	"architecture":         {},
	"capabilities":         {},
	"supported_parameters": {},
	"context_length":       {},
}

// renderCapabilities converts a model's capabilities config into additional
// /v1/models fields. Returns zero values when caps.Empty() is true.
func renderCapabilities(caps config.ModelCapConfig) (arch map[string]any, capsMap map[string]any, params []string, ctxLen int) {
	if caps.Empty() {
		return
	}

	// A decision model's output is answers, not text: llama-server marks it with
	// output_modalities ["decisions"] on its own /v1/models, and clients (the UI
	// category among them) key on that, so we say the same. Copied, never
	// appended in place: caps.Out aliases the live config.
	if caps.Decision && !slices.Contains(caps.Out, "decisions") {
		caps.Out = append(slices.Clone(caps.Out), "decisions")
		if len(caps.In) == 0 {
			caps.In = []string{"text"}
		}
	}

	hasIn := len(caps.In) > 0
	hasOut := len(caps.Out) > 0

	if hasIn || hasOut {
		arch = make(map[string]any)
	}
	if hasIn {
		arch["input_modalities"] = caps.In
	}
	if hasOut {
		arch["output_modalities"] = caps.Out
	}
	if hasIn && hasOut {
		arch["modality"] = strings.Join(caps.In, "+") + "->" + strings.Join(caps.Out, "+")
	}

	// Build capabilities map only if there's something to put in it.
	if hasIn || hasOut || caps.Tools || caps.Reranker || caps.Embedding || caps.Decision || caps.Segmentation || caps.VoiceClone || caps.Music || caps.MusicEdit || caps.MusicScore != "" || caps.MusicTranscribe != "" || caps.Separation || len(caps.ReasoningEffort) > 0 {
		capsMap = make(map[string]any)
	}

	if hasIn {
		if slices.Contains(caps.In, "image") {
			capsMap["vision"] = true
		}
	}
	if hasIn && hasOut {
		if slices.Contains(caps.In, "audio") && slices.Contains(caps.Out, "text") {
			capsMap["audio_transcriptions"] = true
		}
		if slices.Contains(caps.In, "text") && slices.Contains(caps.Out, "audio") {
			capsMap["audio_speech"] = true
		}
		if slices.Contains(caps.In, "text") && slices.Contains(caps.Out, "image") {
			capsMap["image_generation"] = true
		}
		if slices.Contains(caps.In, "image") && slices.Contains(caps.Out, "image") {
			capsMap["image_to_image"] = true
		}
		// A mesh is not an image: out:[3d] is what tells a client (and the Models
		// page's own category bucketing) that this model answers on the 3D route.
		if slices.Contains(caps.In, "image") && slices.Contains(caps.Out, "3d") {
			capsMap["image_to_3d"] = true
		}
		// out:[video] routes to sd-server's ASYNC job API rather than to
		// /sdapi txt2img, so it needs its own flag: an image client that saw
		// only image_generation here would POST a synchronous request that
		// takes minutes and returns a still.
		if slices.Contains(caps.In, "text") && slices.Contains(caps.Out, "video") {
			capsMap["video_generation"] = true
			// A video model that also denoises an audio latent (MiniMax-H3)
			// ships the soundtrack inside the same clip. Surfaced so the player
			// can say so rather than leaving the user to wonder why it has
			// sound when the image models never did.
			if slices.Contains(caps.Out, "audio") {
				capsMap["video_audio"] = true
			}
		}
	}

	if caps.Tools {
		capsMap["function_calling"] = true
		params = []string{"tools", "tool_choice"}
	}

	if caps.Reranker {
		capsMap["reranker"] = true
	}

	if caps.Embedding {
		capsMap["embeddings"] = true
	}

	if caps.Segmentation {
		capsMap["segmentation"] = true
	}

	// Music and separation are flags, not In/Out pairs: text->audio already
	// means audio_speech, and a client that found a music model under that
	// flag would POST /v1/audio/speech to a process that has no such route.
	if caps.Music {
		capsMap["music_generation"] = true
	}
	if caps.MusicEdit {
		capsMap["music_edit"] = true
	}
	if caps.MusicScore != "" {
		capsMap["music_score"] = caps.MusicScore
	}
	if caps.Separation {
		capsMap["audio_separation"] = true
	}
	if caps.MusicTranscribe != "" {
		capsMap["music_transcription"] = caps.MusicTranscribe
	}

	// decision_type names the head (kev, laya, lfm2-d1, ...): what it accepts
	// varies by type (a null state, image files, questions without
	// instructions), so the playground reads it to shape its form.
	if caps.Decision {
		capsMap["decisions"] = true
		if caps.DecisionType != "" {
			capsMap["decision_type"] = caps.DecisionType
		}
	}

	// Speech engines differ in what they can do beyond synthesis: qwentts.cpp
	// registers new voices from a clip, TTS.cpp ships a fixed voice pack. The
	// playground gates its cloning UI on this rather than guessing from whether
	// the model reported named speakers.
	if caps.VoiceClone {
		capsMap["voice_clone"] = true
	}

	// Reasoning effort is a chat-template feature, not a sampler one, so it is
	// advertised as the concrete ladder the template accepts rather than a bare
	// bool: a client that picks a value off this list is guaranteed not to hit
	// the template's raise-on-unknown guard. "reasoning_effort" joins
	// supported_parameters because the request field IS the OpenAI-standard one
	// (normalizeReasoningEffort translates it on the way through).
	if len(caps.ReasoningEffort) > 0 {
		capsMap["reasoning_effort"] = caps.ReasoningEffort
		params = append(params, "reasoning_effort")
	}

	if caps.Context > 0 {
		ctxLen = caps.Context
	}

	return
}

// filterCappedMetadata returns metadata with renderer-owned keys removed.
func filterCappedMetadata(md map[string]any) map[string]any {
	if len(md) == 0 {
		return nil
	}
	filtered := make(map[string]any, len(md))
	for k, v := range md {
		if _, capped := cappedMetadataKeys[k]; !capped {
			filtered[k] = v
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	return filtered
}

// publicModelID is the id a model goes by outside. A UI-set display name (mc.Name)
// is advertised AS the id so external clients see the renamed model; the real id
// stays the config key and still routes. Only a name that routes too: the generated
// config makes it an alias, a hand-written one may not.
func publicModelID(cfg *config.Config, id string) string {
	if n := strings.TrimSpace(cfg.Models[id].Name); n != "" {
		if to, ok := cfg.RealModelName(n); ok && to == id {
			return n
		}
	}
	return id
}

// handleListModels serves the OpenAI-compatible model listing: local models
// (with optional aliases) plus peer models.
func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	created := time.Now().Unix()
	cfg := s.config()
	data := make([]modelRecord, 0, len(cfg.Models))

	newRecord := func(id, name, description string, metadata map[string]any, caps config.ModelCapConfig) modelRecord {
		rec := modelRecord{
			ID:          id,
			Object:      "model",
			Created:     created,
			OwnedBy:     "quartermaster",
			Name:        strings.TrimSpace(name),
			Description: strings.TrimSpace(description),
		}
		rec.Architecture, rec.Capabilities, rec.SupportedParameters, rec.ContextLength = renderCapabilities(caps)
		if !caps.Empty() {
			metadata = filterCappedMetadata(metadata)
		}
		if len(metadata) > 0 {
			rec.Meta = map[string]any{"quartermaster": metadata}
		}
		return rec
	}

	// When the request arrives on a restricted listener, the catalog is limited
	// to the models that listener exposes (scoped=true). Peer models are not in
	// any local group, so they are omitted from restricted listeners.
	allowed, scoped := listenerModelSet(r)
	// An API key may further restrict the catalog to a subset of models. Both
	// scopes apply: a model must pass the listener AND the key to be listed.
	keyAllowed, keyScoped := apiKeyModelSet(r)

	for id, mc := range cfg.Models {
		if mc.Unlisted {
			continue
		}
		if scoped && !allowed[id] {
			continue
		}
		if keyScoped && !keyAllowed[id] {
			continue
		}
		publicID := publicModelID(&cfg, id)
		data = append(data, newRecord(publicID, mc.Name, mc.Description, mc.Metadata, mc.Capabilities))

		if cfg.IncludeAliasesInList {
			for _, alias := range mc.Aliases {
				alias := strings.TrimSpace(alias)
				// The display-name alias is already advertised as publicID above.
				if alias == "" || alias == publicID {
					continue
				}
				data = append(data, newRecord(alias, mc.Name, mc.Description, mc.Metadata, mc.Capabilities))
			}
		}
	}

	if !scoped && !keyScoped {
		for peerID, peer := range cfg.Peers {
			for _, modelID := range peer.Models {
				data = append(data, newRecord(modelID, peerID+": "+modelID, "", map[string]any{"peerID": peerID}, config.ModelCapConfig{}))
			}
		}
	}

	sort.Slice(data, func(i, j int) bool { return data[i].ID < data[j].ID })

	// Echo the Origin so browser clients can read the listing.
	if origin := r.Header.Get("Origin"); origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"object": "list",
		"data":   data,
	})
}

// runningModel is one entry in the /running listing.
type runningModel struct {
	Model string `json:"model"`
	State string `json:"state"`
	Cmd   string `json:"cmd"`
	// LaunchedCmd is the argv the process really runs: Cmd after the spawn
	// guard's rewrites (placement, window, --tensor-split) and before any later
	// config reload. Cmd alone hid a guard that re-placed a pinned
	// --n-cpu-moe 0 as 4. Empty until the process is ready.
	LaunchedCmd string `json:"launchedCmd,omitempty"`
	Proxy       string `json:"proxy"`
	TTL         int    `json:"ttl"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// handleUnload stops every running local process. Peer models are remote and
// unaffected.
func (s *Server) handleUnload(w http.ResponseWriter, r *http.Request) {
	s.local.Unload(apiUnloadTimeout)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// handleRunning lists local processes that are not stopped, joining each model
// ID against its config for the cmd/proxy/ttl/name/description metadata.
func (s *Server) handleRunning(w http.ResponseWriter, r *http.Request) {
	states := s.local.RunningModels()
	list := make([]runningModel, 0, len(states))
	models := s.config().Models
	for id, state := range states {
		mc := models[id]
		launched, _ := s.local.LaunchedCmd(id)
		list = append(list, runningModel{
			Model:       id,
			State:       string(state),
			Cmd:         mc.Cmd,
			LaunchedCmd: launched,
			Proxy:       mc.Proxy,
			TTL:         mc.UnloadAfter,
			Name:        mc.Name,
			Description: mc.Description,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Model < list[j].Model })

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"running": list})
}

// discardResponseWriter satisfies http.ResponseWriter for preload requests,
// dropping the body while capturing the status code.
type discardResponseWriter struct {
	header http.Header
	status int
}

func (d *discardResponseWriter) Header() http.Header {
	if d.header == nil {
		d.header = make(http.Header)
	}
	return d.header
}

func (d *discardResponseWriter) Write(p []byte) (int, error) { return len(p), nil }

func (d *discardResponseWriter) WriteHeader(status int) { d.status = status }

// startPreload fires a background GET / at every model named in
// Hooks.OnStartup.Preload so they are warm before the first real request.
// Preload names are already resolved to real model IDs by config loading.
func (s *Server) startPreload() {
	models := s.config().Hooks.OnStartup.Preload
	if len(models) == 0 {
		return
	}
	go func() {
		for _, modelID := range models {
			if !s.local.Handles(modelID) {
				s.proxylog.Warnf("preload: model %s is not a local model, skipping", modelID)
				continue
			}
			s.proxylog.Infof("preloading model: %s", modelID)

			req, err := http.NewRequestWithContext(s.shutdownCtx, http.MethodGet, "/", nil)
			if err != nil {
				continue
			}
			req = req.WithContext(shared.SetContext(req.Context(), shared.ReqContextData{Model: modelID, ModelID: modelID, Metadata: make(map[string]string)}))

			dw := &discardResponseWriter{status: http.StatusOK}
			s.local.ServeHTTP(dw, req)

			success := dw.status < http.StatusBadRequest
			if !success {
				s.proxylog.Errorf("failed to preload model %s: status %d", modelID, dw.status)
			}
			event.Emit(shared.ModelPreloadedEvent{ModelName: modelID, Success: success})
		}
	}()
}

// handleMetrics serves Prometheus-format performance metrics. Returns 503 when
// performance monitoring is disabled.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if s.perf == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("# performance monitor not available\n"))
		return
	}
	s.perf.MetricsHandler().ServeHTTP(w, r)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// handleRoot sends a browser to the dashboard. A program that says what it takes
// and does not take HTML (curl, an agent) gets the text about this server instead.
func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if accept := r.Header.Get("Accept"); accept != "" && !strings.Contains(accept, "text/html") {
		s.handleLLMsTxt(w, r)
		return
	}
	http.Redirect(w, r, "/ui", http.StatusFound)
}

// explainNotFound answers a path the mux does not know with where to look, in
// place of Go's bare "404 page not found".
func explainNotFound(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		// Only the mux's own refusals have no pattern: 404, or 405 with Allow set.
		refusal := refusalWriter{header: http.Header{}}
		h.ServeHTTP(&refusal, r)
		if refusal.code == http.StatusMethodNotAllowed {
			w.Header().Set("Allow", refusal.header.Get("Allow"))
			shared.SendResponse(w, r, refusal.code, "this path does not take "+r.Method)
			return
		}
		shared.SendResponse(w, r, http.StatusNotFound, "no such path: "+r.URL.Path+". GET /llms.txt explains this server")
	})
}

// refusalWriter keeps the status and headers of an answer and drops its text.
type refusalWriter struct {
	header http.Header
	code   int
}

func (w *refusalWriter) Header() http.Header         { return w.header }
func (w *refusalWriter) WriteHeader(code int)        { w.code = code }
func (w *refusalWriter) Write(b []byte) (int, error) { return len(b), nil }

func handleUpstreamRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/ui/models", http.StatusFound)
}

// handleUpstream proxies ANY request under /upstream/<model>/<path> directly to
// the model's process, bypassing model dispatch by body/query inspection.
func (s *Server) handleUpstream(w http.ResponseWriter, r *http.Request) {
	upstreamPath := r.PathValue("upstreamPath")

	searchName, modelID, remainingPath, found := findModelInPath(s.config(), "/"+upstreamPath)
	if !found {
		shared.SendResponse(w, r, http.StatusNotFound, "model not found")
		return
	}

	// Redirect /upstream/model to /upstream/model/ so relative URLs in upstream
	// responses resolve. 301 for GET/HEAD, 308 otherwise to preserve the method.
	if remainingPath == "/" && !strings.HasSuffix(r.URL.Path, "/") {
		newPath := "/upstream/" + searchName + "/"
		if r.URL.RawQuery != "" {
			newPath += "?" + r.URL.RawQuery
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.Redirect(w, r, newPath, http.StatusMovedPermanently)
		} else {
			http.Redirect(w, r, newPath, http.StatusPermanentRedirect)
		}
		return
	}

	// Strip the /upstream/<model> prefix before forwarding.
	r.URL.Path = remainingPath
	// Pin the resolved model so the router skips body/query extraction.
	*r = *r.WithContext(shared.SetContext(r.Context(), shared.ReqContextData{Model: searchName, ModelID: modelID, Metadata: make(map[string]string)}))

	switch {
	case s.local.Handles(modelID):
		s.local.ServeHTTP(w, r)
	case s.peer.Handles(modelID):
		s.peer.ServeHTTP(w, r)
	default:
		shared.SendResponse(w, r, http.StatusNotFound, "no router for model "+modelID)
	}
}

// findModelInPath walks a slash-separated path, building up segments until one
// matches a configured model. This resolves model names that contain slashes
// (e.g. "author/model"). Returns the matched name, its real model ID, the
// remaining path, and whether a match was found.
func findModelInPath(cfg config.Config, path string) (searchName, realName, remainingPath string, found bool) {
	parts := strings.Split(strings.TrimSpace(path), "/")
	name := ""

	for i, part := range parts {
		if part == "" {
			continue
		}
		if name == "" {
			name = part
		} else {
			name = name + "/" + part
		}

		if modelID, ok := cfg.RealModelName(name); ok {
			return name, modelID, "/" + strings.Join(parts[i+1:], "/"), true
		}
	}

	return "", "", "", false
}
