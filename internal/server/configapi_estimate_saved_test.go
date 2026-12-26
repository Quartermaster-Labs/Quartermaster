package server

import "testing"

func TestSavedLaunchOf(t *testing.T) {
	cases := []struct {
		name string
		cmd  string
		want *savedLaunch
	}{
		{
			name: "multi-stage chain joins back with +",
			cmd: "llama-server -m x.gguf -c 217088\n  --spec-type draft-dflash\n  --spec-type ngram-mod\n" +
				"  -md d.gguf",
			want: &savedLaunch{Ctx: 217088, Spec: "draft-dflash+ngram-mod"},
		},
		{
			name: "long ctx flag, no speculation",
			cmd:  "llama-server -m x.gguf --ctx-size 65536",
			want: &savedLaunch{Ctx: 65536},
		},
		{
			name: "-c is the total over all slots",
			cmd:  "llama-server -m x.gguf -c 958464 --parallel 2",
			want: &savedLaunch{Ctx: 479232},
		},
		{name: "no window flag", cmd: "sd-server -m x.gguf", want: nil},
		{name: "unparsable window", cmd: "llama-server -c auto", want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := savedLaunchOf(tc.cmd)
			if (got == nil) != (tc.want == nil) {
				t.Fatalf("savedLaunchOf = %+v, want %+v", got, tc.want)
			}
			if got != nil && *got != *tc.want {
				t.Fatalf("savedLaunchOf = %+v, want %+v", *got, *tc.want)
			}
		})
	}
}
