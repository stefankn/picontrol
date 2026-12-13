package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/stefankn/picontrol/internal/config"
	"github.com/stefankn/picontrol/internal/oled"
	"github.com/stefankn/picontrol/internal/stats"
	"github.com/stefankn/picontrol/internal/web"
)

// renderPage is the render command: it draws a page from a request on
// stdin, as POST /api/oled/render does, with example figures instead of
// the hardware's.
func renderPage(args []string) error {
	fs := newFlagSet("render")
	configPath := fs.String("config", "", "config file for the saved pages and settings; the defaults without it")
	varsJSON := fs.String("vars", "", `OLED variables as a JSON object, such as '{"title": "Song"}'`)
	asPNG := fs.Bool("png", false, "write the PNG instead of the API's JSON answer")
	asHTTP := fs.Bool("http", false, `write {"status": …, "body": …}, the HTTP answer, even for an invalid request (for the UI's mock backend)`)
	fs.Parse(args)
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return render(os.Stdin, os.Stdout, *configPath, *varsJSON, *asPNG, *asHTTP, time.Now())
}

func render(in io.Reader, out io.Writer, configPath, varsJSON string, asPNG, asHTTP bool, now time.Time) error {
	cfg := config.Default()
	if configPath != "" {
		data, err := os.ReadFile(configPath)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &cfg); err != nil {
			return fmt.Errorf("read %s: %w", configPath, err)
		}
		if err := cfg.Validate(); err != nil {
			return fmt.Errorf("%s: %w", configPath, err)
		}
	}
	var vars map[string]string
	if varsJSON != "" {
		if err := json.Unmarshal([]byte(varsJSON), &vars); err != nil {
			return fmt.Errorf("-vars: %w", err)
		}
	}
	body, err := io.ReadAll(io.LimitReader(in, 1<<20))
	if err != nil {
		return err
	}

	ans, err := web.RenderPage(body, exampleSnapshot(now), cfg, vars)
	if asHTTP {
		status, resp := web.RenderResponse(ans, err)
		return json.NewEncoder(out).Encode(map[string]any{"status": status, "body": resp})
	}
	if err != nil {
		var verrs config.ValidationErrors
		if errors.As(err, &verrs) {
			return verrs
		}
		return err
	}
	if asPNG {
		data, _ := strings.CutPrefix(ans.Image, "data:image/png;base64,")
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return err
		}
		_, err = out.Write(raw)
		return err
	}
	return json.NewEncoder(out).Encode(ans)
}

// exampleSnapshot holds the figures render draws with: believable values,
// the same on every machine, and the time now.
func exampleSnapshot(now time.Time) oled.Snapshot {
	const gib = 1 << 30
	return oled.Snapshot{
		CPUPercent: 12,
		TempC:      48,
		Memory:     stats.Memory{Total: 8 * gib, Used: 2 * gib, Percent: 25},
		HaveMemory: true,
		FanRPM:     2950,
		IPs: []stats.IP{
			{Interface: "eth0", Addr: "192.168.1.42"},
			{Interface: "wlan0", Addr: "192.168.1.43", WiFi: true},
		},
		Disks: []stats.Disk{
			{Name: "nvme0n1", Kind: "nvme", Root: true, Total: 238 * gib, Used: 41 * gib, Percent: 17},
			{Name: "sda", Kind: "usb", Total: 58 * gib, Used: 19 * gib, Percent: 33},
		},
		Hostname: "picontrol",
		Uptime:   76*time.Hour + 12*time.Minute,
		Now:      now,
		Net: []stats.Rate{
			{Interface: "eth0", Kind: stats.KindEthernet, Physical: true, RxBps: 12.3e6, TxBps: 850e3},
			{Interface: "wlan0", Kind: stats.KindWiFi, Physical: true, RxBps: 0, TxBps: 0},
			{Interface: "wg0", Kind: stats.KindVPN, RxBps: 96e3, TxBps: 240e3},
		},
		Containers: &stats.ContainerCounts{Running: 4, Total: 5},
	}
}
