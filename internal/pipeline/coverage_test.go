package pipeline

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func writeTestWAV(t *testing.T, path string, seconds, rate int) {
	t.Helper()
	dataSize := rate * seconds * 2
	buf := make([]byte, 44)
	copy(buf[0:], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:], uint32(36+dataSize))
	copy(buf[8:], "WAVE")
	copy(buf[12:], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:], 16)
	binary.LittleEndian.PutUint16(buf[20:], 1) // PCM
	binary.LittleEndian.PutUint16(buf[22:], 1) // mono
	binary.LittleEndian.PutUint32(buf[24:], uint32(rate))
	binary.LittleEndian.PutUint32(buf[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(buf[32:], 2)
	binary.LittleEndian.PutUint16(buf[34:], 16)
	copy(buf[36:], "data")
	binary.LittleEndian.PutUint32(buf[40:], uint32(dataSize))
	buf = append(buf, make([]byte, dataSize)...)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWAVDuration(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		rate int
		want int
	}{{16000, 10000}, {44100, 10000}} {
		p := filepath.Join(dir, "x.wav")
		writeTestWAV(t, p, 10, tc.rate)
		if got := wavDurationMS(p); got != tc.want {
			t.Errorf("rate %d duration = %d, want %d", tc.rate, got, tc.want)
		}
	}
	bad := filepath.Join(dir, "bad.wav")
	if err := os.WriteFile(bad, []byte("not a wav"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := wavDurationMS(bad); got != 0 {
		t.Fatalf("corrupt wav duration = %d, want 0", got)
	}
}

func TestCoverageWarnsShortTranscript(t *testing.T) {
	b := newBundle(t)
	audio, _ := b.Path("audio/vocals16k.wav")
	writeTestWAV(t, audio, 10, 16000)
	transcript, _ := b.Path("text/transcript.json")
	if err := WriteTranscript(transcript, []Segment{{StartMS: 0, EndMS: 1000, Text: "只转出一秒"}}); err != nil {
		t.Fatal(err)
	}
	var events []Event
	checkCoverage(audio, mustPath(t, b, "audio/16k.wav"), transcript, func(e Event) { events = append(events, e) })
	found := false
	for _, e := range events {
		if e.Kind == "stage.warn" && e.Code == "TRANSCRIPT_INCOMPLETE" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected TRANSCRIPT_INCOMPLETE, got %+v", events)
	}

	if err := WriteTranscript(transcript, []Segment{{StartMS: 0, EndMS: 9500, Text: "覆盖足够"}}); err != nil {
		t.Fatal(err)
	}
	events = nil
	checkCoverage(audio, mustPath(t, b, "audio/16k.wav"), transcript, func(e Event) { events = append(events, e) })
	if len(events) != 0 {
		t.Fatalf("9500/10000 should not warn, got %+v", events)
	}
}
