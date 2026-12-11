package stats

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// Disk is one storage device, with the space of its mounted partitions
// added up.
type Disk struct {
	Name        string // such as "mmcblk0", "nvme0n1", "sda"
	Kind        string // "sd", "nvme" or "usb"
	Root        bool   // holds the root filesystem
	Total, Used uint64 // bytes
	Percent     float64
}

// partition matches the devices picontrol shows and gives the disk's name.
var partition = regexp.MustCompile(`^/dev/((mmcblk\d+)p\d+|(nvme\d+n\d+)p\d+|(sd[a-z]+)\d*)$`)

// statfs is swapped in tests.
var statfs = func(path string) (total, free, avail uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, 0, err
	}
	bs := uint64(st.Bsize)
	return uint64(st.Blocks) * bs, uint64(st.Bfree) * bs, uint64(st.Bavail) * bs, nil
}

// Disks returns the SD card, NVMe and USB disks that have a partition
// mounted, the root disk first.
func Disks(root string) ([]Disk, error) {
	f, err := os.Open(filepath.Join(root, "proc/mounts"))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	byName := map[string]*Disk{}
	avail := map[string]uint64{}
	seen := map[string]bool{} // a partition can be mounted twice
	s := bufio.NewScanner(f)
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) < 2 {
			continue
		}
		dev, mount := fields[0], fields[1]
		m := partition.FindStringSubmatch(dev)
		if m == nil || seen[dev] {
			continue
		}
		seen[dev] = true
		name, kind := m[2], "sd"
		switch {
		case m[3] != "":
			name, kind = m[3], "nvme"
		case m[4] != "":
			name, kind = m[4], "usb"
		}
		total, free, av, err := statfs(mount)
		if err != nil {
			continue
		}
		d := byName[name]
		if d == nil {
			d = &Disk{Name: name, Kind: kind}
			byName[name] = d
		}
		d.Total += total
		d.Used += total - free
		avail[name] += av
		d.Root = d.Root || mount == "/"
	}
	if err := s.Err(); err != nil {
		return nil, err
	}

	var out []Disk
	for name, d := range byName {
		// As df: the share of the space a user can fill.
		if room := d.Used + avail[name]; room > 0 {
			d.Percent = 100 * float64(d.Used) / float64(room)
		}
		out = append(out, *d)
	}
	slices.SortFunc(out, func(a, b Disk) int {
		if a.Root != b.Root {
			if a.Root {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}
