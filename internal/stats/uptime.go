package stats

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ReadUptime reads how long the system has been up from root/proc/uptime.
func ReadUptime(root string) (time.Duration, error) {
	path := filepath.Join(root, "proc/uptime")
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0, fmt.Errorf("%s: empty", path)
	}
	s, err := strconv.ParseFloat(fields[0], 64)
	if err != nil || s < 0 {
		return 0, fmt.Errorf("%s: bad uptime %q", path, fields[0])
	}
	return time.Duration(s * float64(time.Second)), nil
}
