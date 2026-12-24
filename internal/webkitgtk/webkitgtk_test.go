package webkitgtk

import (
	"strings"
	"testing"
)

func TestPlanFor(t *testing.T) {
	cases := []struct {
		name, osRelease, tool, pkg string
	}{
		{"fedora", "NAME=\"Fedora Linux\"\nID=fedora\n", "dnf", "webkit2gtk4.1"},
		{"ubuntu", "ID=ubuntu\nID_LIKE=debian\n", "sh", "libwebkit2gtk-4.1-0"},
		{"mint", "ID=linuxmint\nID_LIKE=\"ubuntu debian\"\n", "sh", "libwebkit2gtk-4.1-0"},
		{"arch", "ID=arch\n", "pacman", "webkit2gtk-4.1"},
		{"cachyos", "ID=cachyos\nID_LIKE=arch\n", "pacman", "webkit2gtk-4.1"},
		{"tumbleweed", "ID=\"opensuse-tumbleweed\"\nID_LIKE=\"opensuse suse\"\n", "zypper", "libwebkit2gtk-4_1-0"},
		{"steamos", "ID=steamos\nID_LIKE=arch\n", "", ""},
		{"nixos", "ID=nixos\n", "", ""},
		{"empty", "", "", ""},
	}
	for _, c := range cases {
		p, ok := planFor(strings.NewReader(c.osRelease))
		if ok != (c.tool != "") {
			t.Errorf("%s: ok = %v", c.name, ok)
			continue
		}
		if !ok {
			continue
		}
		if p.argv[0] != c.tool || p.Package != c.pkg {
			t.Errorf("%s: got %s via %s, want %s via %s", c.name, p.Package, p.argv[0], c.pkg, c.tool)
		}
		if !strings.Contains(p.argv[len(p.argv)-1], c.pkg) {
			t.Errorf("%s: %v does not install %s", c.name, p.argv, c.pkg)
		}
	}
}
