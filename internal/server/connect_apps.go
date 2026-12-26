package server

import (
	"strings"
	"text/template"
)

// The ready-made settings of "Connect an app" (connect.go), one template per app.
//
// Every one was checked against that app's own documentation on 2026-12-26, and pi,
// OpenCode 1 and Codex against their published schemas. When an app changes its
// format, change it here: the dialog and /llms.txt both follow.
//
// The rules they share: the context size is written out, because every one of
// these apps assumes something else for a model it does not know; and wherever an
// app picks a second model for small jobs, it is told to use this one again, so it
// does not make Quartermaster unload it.

type connectApp struct {
	ID    string        `json:"id"`
	Name  string        `json:"name"`
	Note  string        `json:"note,omitempty"`
	Steps []connectStep `json:"steps"`
}

type connectStep struct {
	Text  string        `json:"text"`
	File  string        `json:"file,omitempty"`
	Codes []connectCode `json:"codes"`
}

// connectCode is something to paste. A step with more than one holds the same
// thing for different shells or versions, told apart by Name.
type connectCode struct {
	Name string `json:"name,omitempty"`
	Lang string `json:"lang"`
	Code string `json:"code"`
}

// setupView is what the templates see.
type setupView struct {
	connectDTO
	Output  int    // the longest answer to allow, in tokens
	JSONTry string // the body of the test request
}

const (
	shBash  = "macOS, Linux"
	shPower = "Windows"
	noLimit = 16384 // of an answer, where the context size leaves room for it
)

// connectBodies are the test requests of the kinds that take a small JSON one.
var connectBodies = map[string]string{
	"chat":   `{"model": {{q .ID}}, "messages": [{"role": "user", "content": "Say hello"}]}`,
	"embed":  `{"model": {{q .ID}}, "input": "Hello"}`,
	"rerank": `{"model": {{q .ID}}, "query": "fruit", "documents": ["apple", "car"]}`,
	"image":  `{"model": {{q .ID}}, "prompt": "a red apple"}`,
	"speech": `{"model": {{q .ID}}, "input": "Hello", "response_format": "wav"}`,
}

const (
	tryBash = `curl {{sh (print .Root .Kind.Endpoint)}} \
  -H 'Content-Type: application/json' \
{{- if .NeedsKey}}
  -H 'Authorization: Bearer {{.Key}}' \
{{- end}}
  -d {{sh .JSONTry}}{{if eq .Kind.ID "speech"}} \
  -o hello.wav{{end}}`

	tryPower = `Invoke-RestMethod {{ps (print .Root .Kind.Endpoint)}} -Method Post -ContentType 'application/json'
{{- if .NeedsKey}} -Headers @{Authorization = 'Bearer {{.Key}}'}{{end}} -Body {{ps .JSONTry}}
{{- if eq .Kind.ID "speech"}} -OutFile hello.wav{{else}} | ConvertTo-Json -Depth 9{{end}}`

	tryFileBash = `curl {{sh (print .Root .Kind.Endpoint)}} \
{{- if .NeedsKey}}
  -H 'Authorization: Bearer {{.Key}}' \
{{- end}}
  -F model={{sh .ID}} -F file=@recording.wav`

	tryFilePower = `curl.exe {{ps (print .Root .Kind.Endpoint)}}{{if .NeedsKey}} -H 'Authorization: Bearer {{.Key}}'{{end}} -F {{ps (print "model=" .ID)}} -F 'file=@recording.wav'`

	setupPi = `{
  "$schema": "https://pi.dev/schemas/models.schema.json",
  "providers": {
    "quartermaster": {
      "baseUrl": {{q .Base}},
      "api": "openai-completions",
      "apiKey": {{if .NeedsKey}}{{q .Key}}{{else}}"none"{{end}},
      "models": [
        {
          "id": {{q .ID}},
{{- if .Ctx}}
          "contextWindow": {{.Ctx}},
{{- end}}
          "maxTokens": {{.Output}},
          "input": [{{if .Images}}"text", "image"{{else}}"text"{{end}}],
          "reasoning": {{if .Effort}}true{{else}}false{{end}}
        }
      ]
    }
  }
}`

	setupOpenCode1 = `{
  "$schema": "https://opencode.ai/config.json",
  "model": {{q (print "quartermaster/" .ID)}},
  "small_model": {{q (print "quartermaster/" .ID)}},
  "provider": {
    "quartermaster": {
      "npm": "@ai-sdk/openai-compatible",
      "name": "Quartermaster",
      "options": {
        "baseURL": {{q .Base}}{{if .NeedsKey}},
        "apiKey": {{q .Key}}{{end}}
      },
      "models": {
        {{q .ID}}: {
          "name": {{q .Name}}{{if .Ctx}},
          "limit": { "context": {{.Ctx}}, "output": {{.Output}} }{{end}}{{if .Images}},
          "attachment": true,
          "modalities": { "input": ["text", "image"], "output": ["text"] }{{end}}
        }
      }
    }
  }
}`

	setupOpenCode2 = `{
  "$schema": "https://opencode.ai/config.json",
  "model": {{q (print "quartermaster/" .ID)}},
  "providers": {
    "quartermaster": {
      "name": "Quartermaster",
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": {
        "baseURL": {{q .Base}}{{if .NeedsKey}},
        "apiKey": {{q .Key}}{{end}}
      },
      "models": {
        {{q .ID}}: {
          "name": {{q .Name}},
          "capabilities": { "tools": true, "input": [{{if .Images}}"text", "image"{{else}}"text"{{end}}], "output": ["text"] }{{if .Ctx}},
          "limit": { "context": {{.Ctx}}, "output": {{.Output}} }{{end}}
        }
      }
    }
  }
}`

	setupHermes = `model:
  provider: custom
  default: {{q .ID}}
  base_url: {{q .Base}}
{{- if .NeedsKey}}
  api_key: {{q .Key}}
{{- end}}
{{- if .Ctx}}
  context_length: {{.Ctx}}
{{- end}}`

	setupCodexTop = `model = {{q .ID}}
model_provider = "quartermaster"
{{- if .Ctx}}
model_context_window = {{.Ctx}}
{{- end}}`

	setupCodexProvider = `[model_providers.quartermaster]
name = "Quartermaster"
base_url = {{q .Base}}
wire_api = "responses"
{{- if .NeedsKey}}
env_key = "QUARTERMASTER_API_KEY"
{{- end}}`

	codexKeyBash  = `export QUARTERMASTER_API_KEY='{{.Key}}'` + "\ncodex"
	codexKeyPower = `$env:QUARTERMASTER_API_KEY = '{{.Key}}'` + "\ncodex"

	setupClaudeBash = `export ANTHROPIC_BASE_URL={{sh .Root}}
export ANTHROPIC_AUTH_TOKEN={{if .NeedsKey}}'{{.Key}}'{{else}}'none'{{end}}
export ANTHROPIC_MODEL={{sh .ID}}
export ANTHROPIC_DEFAULT_OPUS_MODEL={{sh .ID}}
export ANTHROPIC_DEFAULT_SONNET_MODEL={{sh .ID}}
export ANTHROPIC_DEFAULT_HAIKU_MODEL={{sh .ID}}
{{- if .Ctx}}
export CLAUDE_CODE_MAX_CONTEXT_TOKENS={{.Ctx}}
{{- end}}
export CLAUDE_CODE_ATTRIBUTION_HEADER=0
claude`

	setupClaudePower = `$env:ANTHROPIC_BASE_URL = {{ps .Root}}
$env:ANTHROPIC_AUTH_TOKEN = {{if .NeedsKey}}'{{.Key}}'{{else}}'none'{{end}}
$env:ANTHROPIC_MODEL = {{ps .ID}}
$env:ANTHROPIC_DEFAULT_OPUS_MODEL = {{ps .ID}}
$env:ANTHROPIC_DEFAULT_SONNET_MODEL = {{ps .ID}}
$env:ANTHROPIC_DEFAULT_HAIKU_MODEL = {{ps .ID}}
{{- if .Ctx}}
$env:CLAUDE_CODE_MAX_CONTEXT_TOKENS = '{{.Ctx}}'
{{- end}}
$env:CLAUDE_CODE_ATTRIBUTION_HEADER = '0'
claude`

	setupPython = `from openai import OpenAI

client = OpenAI(base_url={{q .Base}}, api_key={{if .NeedsKey}}{{q .Key}}{{else}}"none"{{end}})
answer = client.chat.completions.create(
    model={{q .ID}},
    messages=[{"role": "user", "content": "Say hello"}],
)
print(answer.choices[0].message.content)`
)

var connectTemplates = map[string]*template.Template{}

func init() {
	for _, t := range []string{
		tryBash, tryPower, tryFileBash, tryFilePower, setupPi, setupOpenCode1, setupOpenCode2,
		setupHermes, setupCodexTop, setupCodexProvider, codexKeyBash, codexKeyPower, setupClaudeBash, setupClaudePower, setupPython,
	} {
		connectTemplates[t] = template.Must(template.New("").Funcs(connectFuncs).Parse(t))
	}
	for _, t := range connectBodies {
		connectTemplates[t] = template.Must(template.New("").Funcs(connectFuncs).Parse(t))
	}
}

func (v setupView) fill(t string) string {
	var b strings.Builder
	if err := connectTemplates[t].Execute(&b, v); err != nil {
		return err.Error() // a mistake in a template; the tests run every one
	}
	return b.String()
}

// hermesMinCtx is what Hermes demands of a model.
const hermesMinCtx = 64000

func connectSetups(d connectDTO) (test *connectStep, apps []connectApp) {
	v := setupView{connectDTO: d, Output: noLimit}
	if d.Ctx > 0 && d.Ctx/4 < v.Output {
		v.Output = d.Ctx / 4
	}
	code := func(name, lang, t string) connectCode { return connectCode{Name: name, Lang: lang, Code: v.fill(t)} }
	shells := func(bash, power string) []connectCode {
		return []connectCode{code(shBash, "bash", bash), code(shPower, "powershell", power)}
	}

	if body, ok := connectBodies[d.Kind.ID]; ok {
		v.JSONTry = v.fill(body)
		test = &connectStep{Text: "Try it in a terminal", Codes: shells(tryBash, tryPower)}
	} else if d.Kind.ID == "transcribe" {
		test = &connectStep{Text: "Try it in a terminal, with a recording of your own", Codes: shells(tryFileBash, tryFilePower)}
	}
	if d.Kind.ID != "chat" {
		return test, []connectApp{}
	}

	hermes := connectApp{ID: "hermes", Name: "Hermes", Steps: []connectStep{
		{Text: "Replace the model section of this file, then start hermes.", File: "~/.hermes/config.yaml", Codes: []connectCode{code("", "yaml", setupHermes)}},
	}}
	if d.Ctx > 0 && d.Ctx < hermesMinCtx {
		hermes.Note = "Hermes wants at least 64,000 tokens of context. This model runs with " + grouped(d.Ctx) + ", so raise its Context first."
	}
	codex := connectApp{ID: "codex", Name: "Codex", Steps: []connectStep{
		{Text: "Put this at the top of the file, above the first line in [brackets]. It has to be the file in your home folder: Codex ignores these settings in a project.", File: "~/.codex/config.toml", Codes: []connectCode{code("", "toml", setupCodexTop)}},
		{Text: "And this at the end of the same file.", File: "~/.codex/config.toml", Codes: []connectCode{code("", "toml", setupCodexProvider)}},
	}}
	if d.NeedsKey {
		codex.Steps = append(codex.Steps, connectStep{Text: "Codex reads the key from the environment.", Codes: shells(codexKeyBash, codexKeyPower)})
	}
	return test, []connectApp{
		{ID: "pi", Name: "pi", Steps: []connectStep{
			{Text: "Add this to the file. If it already has providers, add quartermaster beside them. Then pick the model with /model, which reads the file again.", File: "~/.pi/agent/models.json", Codes: []connectCode{code("", "json", setupPi)}},
		}},
		{ID: "opencode", Name: "OpenCode", Steps: []connectStep{
			{Text: "Add this to the file, or to an opencode.json in one project. Running opencode --version says which one you have.", File: "~/.config/opencode/opencode.json", Codes: []connectCode{
				code("Version 1", "json", setupOpenCode1), code("Version 2", "json", setupOpenCode2),
			}},
		}},
		hermes,
		codex,
		{ID: "claude", Name: "Claude Code", Note: "Anthropic does not support other models in Claude Code, so some features may not work.", Steps: []connectStep{
			{Text: "Run this in a terminal. Only that terminal uses this model; Claude Code elsewhere stays as it is.", Codes: shells(setupClaudeBash, setupClaudePower)},
		}},
		{ID: "python", Name: "Python", Steps: []connectStep{
			{Text: "With the openai package (pip install openai). Its JavaScript twin takes the same settings.", Codes: []connectCode{code("", "python", setupPython)}},
		}},
	}
}

// llmsText is /llms.txt. Short on purpose: an agent pays for every line.
var llmsText = template.Must(template.New("llms.txt").Funcs(connectFuncs).Parse(`# Quartermaster

> Runs AI models on this computer and serves them over the OpenAI and Anthropic APIs. One address serves every model; the "model" field picks one, and it is loaded when it is asked for.

- OpenAI base URL: {{.Base}}/v1
- Anthropic base URL: {{.Base}}
- API key: {{if .NeedsKey}}required, as "Authorization: Bearer <key>" or "x-api-key: <key>". Ask the user for one (dashboard, API keys).{{else}}not needed. If a program insists on one, send any text.{{end}}
{{- if .Hidden}}

The models are listed to callers with a key: send it with GET {{.Base}}/llms.txt or GET {{.Base}}/v1/models.
{{- end}}
{{- with .One}}

## {{.ID}}

{{about .}}. {{if .Slots}}The context size is for each conversation. {{end}}Endpoint: POST {{.Root}}{{.Kind.Endpoint}}
{{- if .Own}}
Address that serves this model alone: {{.Own}}
{{- end}}
{{- if .NeedsKey}}
{{.Key}} stands for the user's key.
{{- end}}
{{- with .Test}}

### Test
{{- template "codes" .}}
{{- end}}
{{- range .Apps}}

### {{.Name}}
{{- if .Note}}
{{.Note}}
{{- end}}
{{- range .Steps}}
{{.Text}}{{if .File}} File: {{.File}}{{end}}
{{- template "codes" .}}
{{- end}}
{{- end}}
{{- else}}
{{- if .Running}}

## Running now

{{range .Running}}- {{.ID}}: {{about .}}
{{end}}
Use one of these when it will do. Naming another model loads it, which takes from seconds to minutes and may unload a running one that somebody else is using. Requests that find a model busy wait their turn.
{{- else if not .Hidden}}

No model is running. The first request for one loads it, which takes from seconds to minutes: allow a long timeout.
{{- end}}
{{- if .Others}}

## Not running
{{range .Others}}
- {{.ID}}: {{about .}}
{{- end}}
{{- end}}
{{- if .Kinds}}

## Endpoints

- GET {{$.Base}}/v1/models: the models as JSON
{{- range .Kinds}}
- POST {{$.Base}}{{.Endpoint}}: {{.Label}}
{{- if eq .ID "chat"}}
- POST {{$.Base}}/v1/responses and POST {{$.Base}}/v1/messages: the same models over the OpenAI Responses and Anthropic APIs
{{- end}}
{{- end}}
{{- end}}
{{- if not .Hidden}}

## Setting up a program

GET {{.Base}}/llms.txt?model=<model> gives a test command and ready settings for pi, OpenCode, Hermes, Codex, Claude Code and Python. Write the context size into the program's settings: most assume a wrong one for a model they do not know.
{{- end}}
{{- if .Machines}}

## Other computers

These run Quartermaster too, with models and memory of their own. Each has the same endpoints under its address here, and its own llms.txt.
{{range .Machines}}
- {{.Name}}: {{.Base}}/v1, {{.Base}}/llms.txt
{{- end}}
{{- if .Lender}}

{{.Base}}/v1 also takes the models of {{.Lender}}: a request for a model that is not on this computer goes there.
{{- end}}
{{- if .Auto}}

{{.Auto}}/v1 is all of them, this one included: each request goes to the computer that can start on it first, and a conversation stays on the one that has it cached. GET {{.Auto}}/v1/models lists what they have between them. It takes chat, embeddings, pictures, speech and transcription, not video jobs or stored voices.
{{- end}}
{{- end}}
{{- end}}

## Tips

- One conversation keeps one prefix: append to it instead of rewriting earlier messages, and the part already read is not read again.
- Send "X-Conversation-Id: <any stable id>" with every request of a conversation, and a saved cache of it is found again after other work took its place.
{{define "codes"}}{{range .Codes}}
{{if .Name}}{{.Name}}:
{{end}}` + "```" + `{{.Lang}}
{{.Code}}
` + "```" + `{{end}}{{end}}`))
