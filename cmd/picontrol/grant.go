package main

import (
	"errors"
	"flag"
	"fmt"
	"os/user"
	"strconv"

	"github.com/stefankn/picontrol/internal/hw/cpufan"
)

// grantTrips gives a group write access to the CPU fan's active trip
// points. The systemd unit runs it as root before each start, since sysfs
// resets the permissions at boot (D7).
func grantTrips(args []string) error {
	flags := flag.NewFlagSet("grant-trips", flag.ExitOnError)
	group := flags.String("group", "picontrol", "group that gets write access")
	root := flags.String("root", "/", "filesystem root to find sysfs in (for testing)")
	flags.Parse(args)

	g, err := user.LookupGroup(*group)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		return fmt.Errorf("group %s: gid %q: %w", *group, g.Gid, err)
	}
	fan, err := cpufan.Open(*root)
	if err != nil {
		return err
	}
	done, err := fan.GrantTrips(gid)
	if err != nil {
		return err
	}
	if len(done) == 0 {
		return errors.New(fan.Zone() + " has no active trip points")
	}
	fmt.Printf("Group %s can now write the trip points %v of %s.\n", *group, done, fan.Zone())
	return nil
}
