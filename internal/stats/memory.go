package stats

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Memory is the RAM in use, as `free` counts it: total minus available.
type Memory struct {
	Total, Used uint64 // bytes
	Percent     float64
}

// ReadMemory reads root/proc/meminfo.
func ReadMemory(root string) (Memory, error) {
	path := filepath.Join(root, "proc/meminfo")
	f, err := os.Open(path)
	if err != nil {
		return Memory{}, err
	}
	defer f.Close()
	kb := map[string]uint64{}
	s := bufio.NewScanner(f)
	for s.Scan() {
		name, rest, ok := strings.Cut(s.Text(), ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		if n, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
			kb[name] = n
		}
	}
	if err := s.Err(); err != nil {
		return Memory{}, err
	}
	total, avail := kb["MemTotal"], kb["MemAvailable"]
	if total == 0 {
		return Memory{}, fmt.Errorf("%s: no MemTotal", path)
	}
	used := total - min(avail, total)
	return Memory{Total: total * 1024, Used: used * 1024, Percent: 100 * float64(used) / float64(total)}, nil
}
