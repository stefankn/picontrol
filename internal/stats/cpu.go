// Package stats reads system figures for the OLED and, later, the API:
// CPU and memory use, IP addresses and disks. root is the filesystem root,
// "/" outside tests.
package stats

import (
	"bufio"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// CPU measures CPU use between calls of Percent.
type CPU struct {
	root            string
	idle, total     uint64
	haveLastReading bool
}

// NewCPU returns a CPU that reads root/proc/stat.
func NewCPU(root string) *CPU { return &CPU{root: root} }

// Percent returns the CPU use, 0–100, since the previous call. The first
// call measures since boot.
func (c *CPU) Percent() (float64, error) {
	idle, total, err := readCPUStat(filepath.Join(c.root, "proc/stat"))
	if err != nil {
		return 0, err
	}
	dIdle, dTotal := idle, total
	if c.haveLastReading {
		dIdle, dTotal = idle-c.idle, total-c.total
	}
	c.idle, c.total, c.haveLastReading = idle, total, true
	if dTotal == 0 {
		return 0, nil
	}
	return 100 * float64(dTotal-dIdle) / float64(dTotal), nil
}

// readCPUStat sums the "cpu" line: user nice system idle iowait irq softirq
// steal. Idle time is idle plus iowait.
func readCPUStat(path string) (idle, total uint64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0, err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) < 9 || fields[0] != "cpu" {
			continue
		}
		for i, field := range fields[1:9] {
			n, err := strconv.ParseUint(field, 10, 64)
			if err != nil {
				return 0, 0, err
			}
			total += n
			if i == 3 || i == 4 {
				idle += n
			}
		}
		return idle, total, nil
	}
	if err := s.Err(); err != nil {
		return 0, 0, err
	}
	return 0, 0, errors.New(path + ": no cpu line")
}
