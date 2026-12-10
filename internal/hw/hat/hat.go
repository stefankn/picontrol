// Package hat reads the Pironman 5 HAT's identity from the device tree.
package hat

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/stefankn/picontrol/internal/hw/sysfs"
)

// pironman5ID is the product_id of the standard Pironman 5 HAT.
const pironman5ID = 306

// Info is what the HAT EEPROM says about the board.
type Info struct {
	// Found is false when the device tree has no HAT node.
	Found      bool
	ProductID  int    // 306 for the Pironman 5
	ProductVer int    // 10 for the first revision
	PartNumber string // such as "0306V10"
}

// Detect reads the first hat* node under root/proc/device-tree. A missing
// node is not an error: Found is false.
func Detect(root string) (Info, error) {
	dt := filepath.Join(root, "proc/device-tree")
	entries, err := os.ReadDir(dt)
	if err != nil {
		if os.IsNotExist(err) {
			return Info{}, nil
		}
		return Info{}, err
	}

	var hats []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "hat") {
			hats = append(hats, e.Name())
		}
	}
	if len(hats) == 0 {
		return Info{}, nil
	}
	sort.Strings(hats)
	dir := filepath.Join(dt, hats[0])

	id, err := sysfs.ReadHexInt(filepath.Join(dir, "product_id"))
	if err != nil {
		return Info{}, fmt.Errorf("HAT product_id: %w", err)
	}
	ver, err := sysfs.ReadHexInt(filepath.Join(dir, "product_ver"))
	if err != nil {
		return Info{}, fmt.Errorf("HAT product_ver: %w", err)
	}
	return Info{
		Found:      true,
		ProductID:  id,
		ProductVer: ver,
		PartNumber: fmt.Sprintf("%04dV%02d", id, ver),
	}, nil
}

// laterRevision reports whether this is a Pironman 5 newer than V1.0, the
// revision that added the fan LED and the vibration switch.
func (i Info) laterRevision() bool {
	return i.Found && i.ProductID == pironman5ID && i.ProductVer != 10
}

// HasFanLED reports whether the board has the fan LED on GPIO 5.
func (i Info) HasFanLED() bool { return i.laterRevision() }

// HasVibrationSwitch reports whether the board has the vibration switch on
// GPIO 26.
func (i Info) HasVibrationSwitch() bool { return i.laterRevision() }
