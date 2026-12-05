//go:build !windows

package server

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// sysAvailRAMGB is MemAvailable from /proc/meminfo. Where that file does not
// exist (darwin) it reports false and the caller skips its check.
func sysAvailRAMGB() (float64, bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && fields[0] == "MemAvailable:" {
			kb, err := strconv.ParseFloat(fields[1], 64)
			if err != nil {
				return 0, false
			}
			return kb / (1 << 20), true
		}
	}
	return 0, false
}
