package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/stefankn/picontrol/internal/update"
)

// installedBinary is where install.sh puts picontrol. An update keeps the
// one before it next to it, as installedBinary + ".previous".
const installedBinary = "/usr/local/bin/picontrol"

// runUpdate installs the latest release, or the one given with -version,
// by running its install.sh (D14). If that fails, it puts the binary it
// replaced back.
func runUpdate(args []string) error {
	flags := flag.NewFlagSet("update", flag.ExitOnError)
	check := flags.Bool("check", false, "only say whether a newer release is out")
	want := flags.String("version", "", "install this release, such as v0.3.0, instead of the latest")
	flags.Parse(args)
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if !*check && os.Geteuid() != 0 {
		return errors.New("run it as root: sudo picontrol update")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	client := &update.Client{UserAgent: "picontrol/" + version}
	var (
		rel update.Release
		err error
	)
	if *want != "" {
		tag := *want
		if !strings.HasPrefix(tag, "v") {
			tag = "v" + tag
		}
		rel, err = client.ByTag(ctx, tag)
	} else {
		rel, err = client.Latest(ctx)
	}
	if err != nil {
		return err
	}

	if rel.Tag == version {
		fmt.Printf("picontrol %s is up to date.\n", version)
		return nil
	}
	if *check {
		fmt.Printf("picontrol %s is installed; %s is available: %s\n", version, rel.Tag, rel.URL)
		hint := "sudo picontrol update"
		if *want != "" {
			hint += " -version " + rel.Tag
		}
		fmt.Println("To install it: " + hint)
		return nil
	}

	fmt.Printf("==> Updating picontrol %s to %s\n", version, rel.Tag)
	tmp, err := os.MkdirTemp("", "picontrol-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	folder, err := client.Fetch(ctx, rel, tmp)
	if err != nil {
		return err
	}
	fmt.Printf("==> Downloaded %s and checked it against %s\n", update.AssetName(rel.Tag), update.SumsName)

	previous := installedBinary + ".previous"
	backedUp := false
	if _, err := os.Stat(installedBinary); err == nil {
		if err := copyFile(installedBinary, previous); err != nil {
			return fmt.Errorf("keeping the current binary: %w", err)
		}
		backedUp = true
	}

	install := exec.CommandContext(ctx, "bash", filepath.Join(folder, "install.sh"))
	install.Dir = folder
	install.Stdin, install.Stdout, install.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = install.Run()
	if err == nil {
		return nil
	}
	if !backedUp {
		return fmt.Errorf("install.sh of %s failed (%v), and there was no binary to put back", rel.Tag, err)
	}
	fmt.Fprintf(os.Stderr, "picontrol update: install.sh of %s failed (%v); putting %s back\n", rel.Tag, err, version)

	if err := copyFile(previous, installedBinary); err != nil {
		return fmt.Errorf("putting %s back: %w; the old binary is in %s", version, err, previous)
	}
	restart := exec.Command("systemctl", "restart", "picontrol.service")
	restart.Stdout, restart.Stderr = os.Stdout, os.Stderr
	if err := restart.Run(); err != nil {
		return fmt.Errorf("put %s back, but restarting it failed: %w", version, err)
	}
	return fmt.Errorf("put %s back and restarted it. The unit and polkit rule of %s stay installed. See: journalctl -u picontrol -n 50", version, rel.Tag)
}

// copyFile copies src to dst through a temporary file renamed over dst,
// so dst is replaced in one step even while it runs.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o755); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
