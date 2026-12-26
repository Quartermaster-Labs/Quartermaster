package server

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"sync"

	"github.com/quartermaster-labs/quartermaster/internal/link"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
)

// Borrowing: a request for a model this machine does not have goes to one chosen
// connected machine instead of failing. It is what lets a laptop without models
// serve http://localhost:1250/v1 as if they were on it.
//
// The plain address still means this machine: a model that exists here is never
// looked for anywhere else, so turning this on changes nothing that worked. Off
// until a machine is chosen, and only for whoever may use /m/ (machineDoor).

// lender is the machine to borrow from for this request, "" for none.
func (s *Server) lender(r *http.Request) string {
	if s.machines == nil {
		return ""
	}
	id := s.machines.Borrow()
	if id == "" {
		return ""
	}
	if _, linked := linkedFrom(r); linked || s.machineDoor(r) != "" {
		return "" // one hop only
	}
	return id
}

// borrowMiddleware stands behind the request context and before everything that
// works on a model of this machine.
func (s *Server) borrowMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := shared.FetchContext(r, s.config())
		if err != nil || s.local.Handles(data.ModelID) || s.peer.Handles(data.ModelID) {
			next.ServeHTTP(w, r)
			return
		}
		if id := s.lender(r); id != "" {
			s.proxylog.Debugf("machines: no model %q here, asking %s", data.Model, id)
			s.forwardTo(w, r, id, "")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handleModelCatalog is GET /v1/models with the lender's models among them.
func (s *Server) handleModelCatalog(w http.ResponseWriter, r *http.Request) {
	if id := s.lender(r); id != "" {
		if _, st, err := s.machines.Transport(id); err == nil && usable(st) {
			s.mergedModels(w, r, []link.State{st})
			return
		}
	}
	s.handleListModels(w, r)
}

// mergedModels answers with this machine's models and those of others. Of two
// with one name, the first machine's entry is listed.
func (s *Server) mergedModels(w http.ResponseWriter, r *http.Request, others []link.State) {
	type list struct {
		Data []json.RawMessage `json:"data"`
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*outlookTimeout)
	defer cancel()
	here := &bufferedAnswer{header: http.Header{}}
	s.handleListModels(here, r)
	lists := make([]list, len(others)+1)
	_ = json.Unmarshal(here.body.Bytes(), &lists[0])
	var wg sync.WaitGroup
	for i, st := range others {
		wg.Go(func() { _ = s.askLink(ctx, st.ID(), "/v1/models", &lists[i+1]) })
	}
	wg.Wait()

	models := map[string]json.RawMessage{}
	for _, l := range lists {
		for _, m := range l.Data {
			var id struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(m, &id) == nil && models[id.ID] == nil {
				models[id.ID] = m
			}
		}
	}
	data := make([]json.RawMessage, 0, len(models))
	for _, id := range slices.Sorted(maps.Keys(models)) {
		data = append(data, models[id])
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
	writeJSON(w, map[string]any{"object": "list", "data": data})
}

type bufferedAnswer struct {
	header http.Header
	body   bytes.Buffer
}

func (b *bufferedAnswer) Header() http.Header         { return b.header }
func (b *bufferedAnswer) WriteHeader(int)             {}
func (b *bufferedAnswer) Write(p []byte) (int, error) { return b.body.Write(p) }

// PUT /api/machines/borrow {machine}: "" stops it.
func (s *Server) handleMachineBorrow(w http.ResponseWriter, r *http.Request) {
	if !s.requireMachines(w, r) {
		return
	}
	var in struct {
		Machine *string `json:"machine"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Machine == nil {
		shared.SendResponse(w, r, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := s.machines.SetBorrow(*in.Machine); err != nil {
		s.machineError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
