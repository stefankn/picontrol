package ws2812

import (
	"bytes"
	"testing"
)

func TestEncode(t *testing.T) {
	got := Encode(nil, []RGB{{R: 0xFF, G: 0x00, B: 0x81}})
	if want := 24 + 2*resetBytes; len(got) != FrameSize(1) || len(got) != want {
		t.Fatalf("len = %d, want %d", len(got), want)
	}
	if resetBytes*8*1e6/SPIHz < 280 {
		t.Errorf("reset is %v µs; WS2812B needs at least 280", resetBytes*8*1e6/SPIHz)
	}
	zeros := make([]byte, resetBytes)
	if !bytes.Equal(got[:resetBytes], zeros) || !bytes.Equal(got[len(got)-resetBytes:], zeros) {
		t.Error("reset bytes are not zero")
	}
	var want []byte
	want = append(want, bytes.Repeat([]byte{bit0}, 8)...) // G 0x00
	want = append(want, bytes.Repeat([]byte{bit1}, 8)...) // R 0xFF
	want = append(want, bit1)                             // B 0x81
	want = append(want, bytes.Repeat([]byte{bit0}, 6)...)
	want = append(want, bit1)
	if data := got[resetBytes : len(got)-resetBytes]; !bytes.Equal(data, want) {
		t.Errorf("data = %08b\nwant   %08b", data, want)
	}
}

func TestEncodeReusesBuffer(t *testing.T) {
	buf := bytes.Repeat([]byte{0xAA}, 1000)
	got := Encode(buf, []RGB{{}, {}})
	if &got[0] != &buf[0] {
		t.Error("buffer not reused")
	}
	for i, b := range got[:resetBytes] {
		if b != 0 {
			t.Fatalf("byte %d = %#x, old content left in reset", i, b)
		}
	}
	if got[len(got)-1] != 0 {
		t.Error("trailing reset not cleared")
	}
}
