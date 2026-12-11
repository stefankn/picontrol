package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/stefankn/picontrol/internal/hw/cpufan"
)

// restoreTrips writes back the CPU fan trip points the kernel had when
// picontrol first ran in this boot. The uninstall script runs it.
func restoreTrips(args []string) error {
	flags := flag.NewFlagSet("restore-trips", flag.ExitOnError)
	stateDir := flags.String("state-dir", defaultStateDir, "directory picontrol keeps its state in")
	root := flags.String("root", "/", "filesystem root to find sysfs in (for testing)")
	flags.Parse(args)

	fan, err := cpufan.Open(*root)
	if err != nil {
		return err
	}
	path := filepath.Join(*stateDir, cpufan.OriginalFile)
	err = fan.RestoreOriginal(path)
	if errors.Is(err, fs.ErrNotExist) {
		fmt.Println("No saved trip points in " + path + "; the kernel's defaults return at the next reboot.")
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Println("Restored the trip points saved in " + path + ".")
	return nil
}
