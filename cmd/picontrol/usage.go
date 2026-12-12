package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// command is a subcommand: picontrol <name> [args].
type command struct {
	name    string
	args    string // shown after the name in the usage line
	summary string // one line, for the command list
	detail  string // more text for the command's own help, or ""
	run     func(args []string) error
}

// commands lists the subcommands in the order the help shows them. It is a
// function, not a variable, because the commands' flag sets look
// themselves up in it.
func commands() []command {
	return []command{
		{
			name:    "probe",
			args:    "[-watch 1s]",
			summary: "print the hardware found; only reads, needs no root",
			detail: "Prints the HAT, the thermal zone and its trip points, the CPU fan, the case fans,\n" +
				"the LEDs, the OLED and the power button. It doesn't touch the config, so it can\n" +
				"run while the service or SunFounder's software is running.",
			run: probe,
		},
		{
			name:    "restore-trips",
			args:    "[-state-dir dir]",
			summary: "put back the CPU fan trip points the kernel had at boot",
			detail: "Writes back the trip points picontrol saved when it first ran in this boot.\n" +
				"The uninstall script runs it.",
			run: restoreTrips,
		},
		{
			name:    "grant-trips",
			args:    "[-group name]",
			summary: "let a group write the CPU fan trip points (root)",
			detail: "sysfs resets the permissions at every boot, so the systemd unit runs this as\n" +
				"root before each start of the service.",
			run: grantTrips,
		},
		{
			name:    "update",
			args:    "[-check] [-version vX.Y.Z]",
			summary: "install the latest release from GitHub (root)",
			detail: "Downloads the release and runs its install.sh. If that fails, the binary it\n" +
				"replaced is put back.",
			run: runUpdate,
		},
		{
			name:    "render",
			args:    "[-config file] [-vars json] [-png] < request.json",
			summary: "draw an OLED page as an image, with example figures",
			detail: "Reads a request as POST /api/oled/render takes it, such as {\"page\": \"mix\"} or\n" +
				"{\"custom_page\": {\"elements\": [...]}, \"t_ms\": 0}, and writes the answer: a 128×64 PNG.\n" +
				"It uses fixed example figures and touches no hardware, so it runs anywhere.",
			run: renderPage,
		},
		{
			name:    "version",
			summary: "print the version",
			run:     printVersion,
		},
		{
			name:    "help",
			args:    "[command]",
			summary: "print this help, or a command's",
			run:     printHelp,
		},
	}
}

func lookupCommand(name string) (command, bool) {
	for _, c := range commands() {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

// helpOutput, if not nil, is where the commands' flag sets write. The help
// command sets it to stdout, which is where help asked for belongs; -h and
// bad flags go to stderr, as the flag package does.
var helpOutput io.Writer

// newFlagSet makes the flag set of the subcommand name, with a usage that
// describes it.
func newFlagSet(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	if helpOutput != nil {
		fs.SetOutput(helpOutput)
	}
	fs.Usage = func() { commandUsage(fs.Output(), name, fs) }
	return fs
}

func commandUsage(w io.Writer, name string, fs *flag.FlagSet) {
	c, _ := lookupCommand(name)
	fmt.Fprintf(w, "Usage: %s\n\n", strings.TrimSpace("picontrol "+c.name+" "+c.args))
	fmt.Fprintln(w, capitalize(c.summary)+".")
	if c.detail != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, c.detail)
	}
	if fs != nil && hasFlags(fs) {
		fmt.Fprintln(w, "\nFlags:")
		fs.PrintDefaults()
	}
}

// mainUsage is the help of picontrol itself: the service's flags and the
// list of commands.
func mainUsage() {
	w := flag.CommandLine.Output()
	fmt.Fprint(w, `Usage:
  picontrol [flags]             run the service
  picontrol <command> [flags]   run a command

Commands:
`)
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-14s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w, "\nFlags of the service:")
	flag.PrintDefaults()
	fmt.Fprintln(w, "\nRun 'picontrol help <command>' or 'picontrol <command> -h' for a command's flags.")
}

// printHelp is the help command.
func printHelp(args []string) error {
	fs := newFlagSet("help")
	fs.Parse(args)
	switch fs.NArg() {
	case 0:
		flag.CommandLine.SetOutput(os.Stdout)
		mainUsage()
		return nil
	case 1:
		c, ok := lookupCommand(fs.Arg(0))
		if !ok {
			return fmt.Errorf("unknown command %q", fs.Arg(0))
		}
		// Each command's flags are defined where it parses them, so ask it
		// for its help the same way a user would.
		if c.name == "help" {
			commandUsage(os.Stdout, "help", nil)
			return nil
		}
		helpOutput = os.Stdout
		return c.run([]string{"-h"})
	default:
		return fmt.Errorf("unexpected argument %q", fs.Arg(1))
	}
}

func hasFlags(fs *flag.FlagSet) bool {
	found := false
	fs.VisitAll(func(*flag.Flag) { found = true })
	return found
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
