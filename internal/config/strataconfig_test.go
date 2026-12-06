package config

import "testing"

// A batched Strata model never saves slots: the engine 501s save/restore with
// batch slots, and the slot cache's per-slot gate would serialize it.
func TestStrataConfig_SavesSlots(t *testing.T) {
	cases := []struct {
		sc   StrataConfig
		want bool
	}{
		{StrataConfig{}, false},
		{StrataConfig{SlotSavePath: "D:/kv"}, true},
		{StrataConfig{SlotSavePath: "D:/kv", Parallel: 1}, true},
		{StrataConfig{SlotSavePath: "D:/kv", Parallel: 2}, false},
		{StrataConfig{Parallel: 2}, false},
	}
	for _, c := range cases {
		if got := c.sc.SavesSlots(); got != c.want {
			t.Errorf("%+v: SavesSlots = %v, want %v", c.sc, got, c.want)
		}
	}
}
