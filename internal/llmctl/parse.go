package llmctl

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hhx465453939/stemscribe/internal/polish"
)

// maxInputBytes caps what the workspace will read. A transcript is text; a
// multi-gigabyte file here means the user picked the wrong file, and reading it
// would stall the UI for no reason.
const maxInputBytes = 32 << 20

type parsedInput struct {
	Segments []polish.Segment
	Text     string
	Title    string
	Source   string
}

// parseInput turns a path or pasted text into either anchored segments or plain
// text. Anchored input is preferred whenever timestamps exist, because only that
// mode can verify that no line lost its timestamp.
func parseInput(path, text string) (parsedInput, error) {
	if strings.TrimSpace(path) == "" {
		body := strings.TrimSpace(text)
		if body == "" {
			return parsedInput{}, fmt.Errorf("nothing to polish: provide a file or paste some text")
		}
		// Pasting a subtitle/JSON transcript is a normal way to use the workspace;
		// treating it as plain text would silently drop the timestamps.
		if strings.Contains(body, "-->") {
			if segs, err := parseSRT(body); err == nil && len(segs) > 0 {
				return parsedInput{Segments: segs, Title: "pasted text", Source: "pasted"}, nil
			}
		}
		if strings.HasPrefix(body, "[") || strings.HasPrefix(body, "{") {
			if segs, err := parseTranscriptJSON(body); err == nil && len(segs) > 0 {
				return parsedInput{Segments: segs, Title: "pasted text", Source: "pasted"}, nil
			}
		}
		return parsedInput{Text: body, Title: "pasted text", Source: "pasted"}, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return parsedInput{}, fmt.Errorf("read input: %w", err)
	}
	if info.IsDir() {
		return parsedInput{}, fmt.Errorf("input must be a text file, not a folder")
	}
	if info.Size() > maxInputBytes {
		return parsedInput{}, fmt.Errorf("input is %d MB; the workspace only reads text files up to %d MB",
			info.Size()>>20, maxInputBytes>>20)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return parsedInput{}, fmt.Errorf("read input: %w", err)
	}
	body := strings.TrimSpace(string(raw))
	if body == "" {
		return parsedInput{}, fmt.Errorf("input file is empty")
	}
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	ext := strings.ToLower(filepath.Ext(path))

	switch ext {
	case ".srt":
		segs, err := parseSRT(body)
		if err != nil {
			return parsedInput{}, err
		}
		return parsedInput{Segments: segs, Title: title, Source: path}, nil
	case ".vtt":
		segs, err := parseVTT(body)
		if err != nil {
			return parsedInput{}, err
		}
		return parsedInput{Segments: segs, Title: title, Source: path}, nil
	case ".json":
		segs, err := parseTranscriptJSON(body)
		if err != nil {
			return parsedInput{}, err
		}
		return parsedInput{Segments: segs, Title: title, Source: path}, nil
	}

	// Sniff unknown extensions: a transcript saved as .txt is common, and sending
	// timestamped text through plain mode would silently drop the anchors.
	if strings.Contains(body, "-->") {
		if segs, err := parseSRT(body); err == nil && len(segs) > 0 {
			return parsedInput{Segments: segs, Title: title, Source: path}, nil
		}
	}
	if strings.HasPrefix(body, "[") || strings.HasPrefix(body, "{") {
		if segs, err := parseTranscriptJSON(body); err == nil && len(segs) > 0 {
			return parsedInput{Segments: segs, Title: title, Source: path}, nil
		}
	}
	return parsedInput{Text: body, Title: title, Source: path}, nil
}

type transcriptEntry struct {
	StartMS int    `json:"start_ms"`
	EndMS   int    `json:"end_ms"`
	Text    string `json:"text"`
}

func parseTranscriptJSON(body string) ([]polish.Segment, error) {
	var entries []transcriptEntry
	if err := json.Unmarshal([]byte(body), &entries); err != nil {
		var envelope struct {
			Segments []transcriptEntry `json:"segments"`
		}
		if err2 := json.Unmarshal([]byte(body), &envelope); err2 != nil {
			return nil, fmt.Errorf("parse transcript JSON: %w", err)
		}
		entries = envelope.Segments
	}
	return toSegments(entries)
}

func toSegments(entries []transcriptEntry) ([]polish.Segment, error) {
	out := make([]polish.Segment, 0, len(entries))
	for _, e := range entries {
		text := strings.TrimSpace(e.Text)
		if text == "" {
			continue
		}
		out = append(out, polish.Segment{StartMS: e.StartMS, EndMS: e.EndMS, Text: text})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("transcript has no lines with text")
	}
	return out, nil
}

// parseSRT handles both SRT and VTT cues: the only difference that matters here
// is the decimal separator, and the body parser ignores cue identifiers.
func parseSRT(body string) ([]polish.Segment, error) {
	return parseCues(body, false)
}

func parseVTT(body string) ([]polish.Segment, error) {
	return parseCues(body, true)
}

func parseCues(body string, vtt bool) ([]polish.Segment, error) {
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	blocks := strings.Split(body, "\n\n")
	out := make([]polish.Segment, 0, len(blocks))
	for _, block := range blocks {
		lines := strings.Split(block, "\n")
		idx := -1
		for i, line := range lines {
			if strings.Contains(line, "-->") {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue
		}
		start, end, err := parseCueTimes(lines[idx])
		if err != nil {
			continue
		}
		text := strings.TrimSpace(strings.Join(lines[idx+1:], " "))
		if text == "" {
			continue
		}
		out = append(out, polish.Segment{StartMS: start, EndMS: end, Text: text})
	}
	if len(out) == 0 {
		if vtt {
			return nil, fmt.Errorf("no VTT cues found")
		}
		return nil, fmt.Errorf("no SRT cues found")
	}
	return out, nil
}

func parseCueTimes(line string) (start, end int, err error) {
	parts := strings.Split(line, "-->")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("bad cue line %q", line)
	}
	start, err = parseClock(parts[0])
	if err != nil {
		return 0, 0, err
	}
	// The end half may carry VTT cue settings ("align:start position:0%").
	endPart := strings.Fields(strings.TrimSpace(parts[1]))
	if len(endPart) == 0 {
		return 0, 0, fmt.Errorf("bad cue end %q", line)
	}
	end, err = parseClock(endPart[0])
	if err != nil {
		return 0, 0, err
	}
	return start, end, nil
}

// parseClock accepts HH:MM:SS,mmm / HH:MM:SS.mmm / MM:SS.mmm.
func parseClock(s string) (int, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("empty timestamp")
	}
	s = strings.Replace(s, ",", ".", 1)
	main, frac := s, ""
	if i := strings.Index(s, "."); i >= 0 {
		main, frac = s[:i], s[i+1:]
	}
	fields := strings.Split(main, ":")
	if len(fields) < 2 || len(fields) > 3 {
		return 0, fmt.Errorf("bad timestamp %q", s)
	}
	nums := make([]int, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil || n < 0 {
			return 0, fmt.Errorf("bad timestamp %q", s)
		}
		nums = append(nums, n)
	}
	var h, m, sec int
	if len(nums) == 3 {
		h, m, sec = nums[0], nums[1], nums[2]
	} else {
		m, sec = nums[0], nums[1]
	}
	if m >= 60 || sec >= 60 {
		return 0, fmt.Errorf("bad timestamp %q", s)
	}
	ms := h*3600*1000 + m*60*1000 + sec*1000
	if frac != "" {
		if len(frac) > 3 {
			frac = frac[:3]
		}
		for len(frac) < 3 {
			frac += "0"
		}
		n, err := strconv.Atoi(frac)
		if err != nil {
			return 0, fmt.Errorf("bad timestamp %q", s)
		}
		ms += n
	}
	return ms, nil
}
