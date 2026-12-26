package main

import (
	"math"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// memoriaTotal da los octetos del aparato o, si es menos, los que deja el grupo de control. 0 si no se sabe.
func memoriaTotal() int64 {
	total := int64(0)
	var s syscall.Sysinfo_t
	if syscall.Sysinfo(&s) == nil {
		total = int64(uint64(s.Totalram) * uint64(max(s.Unit, 1)))
	}
	for _, f := range []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if v, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && v > 0 && v < math.MaxInt64/2 && (total == 0 || v < total) {
			total = v
		}
	}
	return total
}
