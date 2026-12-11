package control

import (
	"context"
	"errors"
	"testing"
	"time"
)

type recordingOLED struct{ calls chan string }

func (o recordingOLED) Next()         { o.calls <- "next" }
func (o recordingOLED) Prev()         { o.calls <- "prev" }
func (o recordingOLED) Wake()         { o.calls <- "wake" }
func (o recordingOLED) ShowShutdown() { o.calls <- "shutdown_screen" }

func TestPowerOneAtATime(t *testing.T) {
	oled := recordingOLED{calls: make(chan string, 10)}
	release := make(chan struct{})
	ran := make(chan string, 2)
	p := &Power{
		Exec: func(ctx context.Context, action string) error {
			ran <- action
			<-release
			return nil
		},
		OLED:    oled,
		Timeout: time.Second,
	}

	if err := p.Do("reboot"); err != nil {
		t.Fatal(err)
	}
	if got := <-oled.calls; got != "shutdown_screen" {
		t.Errorf("first OLED call %q, want shutdown_screen", got)
	}
	if got := <-ran; got != "reboot" {
		t.Errorf("ran %q, want reboot", got)
	}
	if err := p.Do("poweroff"); !errors.Is(err, ErrPowerBusy) {
		t.Errorf("second Do: err %v, want ErrPowerBusy", err)
	}
	if err := p.Do("halt"); err == nil {
		t.Error("unknown action accepted")
	}
	close(release)

	// Once the first call is done, another may start.
	for deadline := time.Now().Add(time.Second); ; time.Sleep(time.Millisecond) {
		if err := p.Do("poweroff"); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Power stayed busy")
		}
	}
	if got := <-ran; got != "poweroff" {
		t.Errorf("ran %q, want poweroff", got)
	}
}

func TestPowerFailureWakes(t *testing.T) {
	oled := recordingOLED{calls: make(chan string, 10)}
	p := &Power{
		Exec:    func(context.Context, string) error { return errors.New("access denied") },
		OLED:    oled,
		Timeout: time.Second,
	}
	if err := p.Do("poweroff"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"shutdown_screen", "wake"} {
		select {
		case got := <-oled.calls:
			if got != want {
				t.Errorf("OLED call %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("no %s call", want)
		}
	}
}
