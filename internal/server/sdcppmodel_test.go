package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/quartermaster-labs/quartermaster/internal/config"
	"github.com/quartermaster-labs/quartermaster/internal/shared"
	"github.com/tidwall/gjson"
)

// sd-server 1154 400s a string `model` on vid_gen; the routing id must not reach it.
func TestServer_FilterMiddlewareDropsSDCppModel(t *testing.T) {
	cfg := config.Config{Models: map[string]config.ModelConfig{
		"h3":    {Cmd: "sd-server.exe --diffusion-model h3.gguf"},
		"llama": {Cmd: "llama-server.exe -m x.gguf"},
	}}
	run := func(path, model, body string) string {
		var got string
		h := CreateFilterMiddleware(cfg)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			got = string(b)
		}))
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(shared.SetContext(req.Context(), shared.ReqContextData{Model: model, ModelID: model}))
		h.ServeHTTP(httptest.NewRecorder(), req)
		return got
	}

	got := run("/sdcpp/v1/vid_gen", "h3", `{"model":"h3","prompt":"a fox","video_frames":9}`)
	if gjson.Get(got, "model").Exists() || gjson.Get(got, "prompt").String() != "a fox" || gjson.Get(got, "video_frames").Int() != 9 {
		t.Errorf("vid_gen string model not dropped cleanly: %s", got)
	}
	obj := `{"model":{"recipe":"r"},"prompt":"a fox"}`
	if got := run("/sdcpp/v1/vid_gen", "h3", obj); gjson.Get(got, "model.recipe").String() != "r" {
		t.Errorf("selection object should pass through: %s", got)
	}
	if got := run("/sdapi/v1/txt2img", "h3", `{"model":"h3","prompt":"a fox"}`); gjson.Get(got, "model").String() != "h3" {
		t.Errorf("other routes must keep model: %s", got)
	}
	if got := run("/sdcpp/v1/vid_gen", "llama", `{"model":"llama"}`); gjson.Get(got, "model").String() != "llama" {
		t.Errorf("non-sd-server model touched: %s", got)
	}
}
