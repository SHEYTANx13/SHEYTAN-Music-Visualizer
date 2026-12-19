// cues.go — strict, fail-closed parsers for .lrc (standard and
// enhanced word-level tolerated) and .srt lyric/caption cues feeding
// the immutable timeline. Pure Go, stdlib only, deterministic: the
// parsers depend only on their input bytes.
//
// Fail-closed contract: a malformed timestamp or block is an ERROR
// (with the offending line/block number), never a silently dropped
// cue — a half-parsed lyric sheet would mislead the overlay renderer.

package timeline

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ParseLRC parses standard .lrc lyrics into cues. Supported forms:
//
//	[mm:ss]text            [mm:ss.xx]text           [mm:ss.xxx]text
//	[mm:ss.xx][mm:ss.yy]   repeated stamps on one line
//	<mm:ss.xx>             enhanced word-level tags (stripped; the
//	                       word-level split is the overlay layer's job)
//	[ar:...][ti:...]       metadata tags (ignored)
//
// Every parsed stamp becomes one open-ended lyric cue (End == 0: the
// .lrc convention — active until the next cue). Lines with no usable
// stamp and no text are skipped; a malformed stamp is an error.
func ParseLRC(data []byte) ([]Cue, error) {
	var cues []Cue
	for lineNo, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "[") {
			continue // bare text without a stamp is not a timed cue
		}
		var stamps []time.Duration
		text := line
		for strings.HasPrefix(text, "[") {
			close := strings.IndexByte(text, ']')
			if close < 0 {
				return nil, fmt.Errorf("lrc line %d: unclosed bracket: %q", lineNo+1, line)
			}
			token := text[1:close]
			text = text[close+1:]
			ts, err := parseLRCTimestamp(token)
			if err != nil {
				if isMetadataTag(token) {
					continue
				}
				return nil, fmt.Errorf("lrc line %d: %v", lineNo+1, err)
			}
			stamps = append(stamps, ts)
		}
		text = strings.TrimSpace(stripWordTags(text))
		if len(stamps) == 0 {
			continue // metadata-only line
		}
		for _, ts := range stamps {
			cues = append(cues, Cue{
				Start: ts,
				Text:  text,
				Kind:  CueLyric,
			})
		}
	}
	return cues, nil
}

func isMetadataTag(token string) bool {
	if len(token) == 0 || token[0] == '<' {
		return false
	}
	for _, key := range []string{"ar", "ti", "al", "by", "offset", "re", "ve", "length"} {
		if strings.EqualFold(token, key) || strings.HasPrefix(strings.ToLower(token), key+":") {
			return true
		}
	}
	return false
}

// parseLRCTimestamp parses "mm:ss", "mm:ss.xx" or "mm:ss.xxx".
func parseLRCTimestamp(token string) (time.Duration, error) {
	parts := strings.SplitN(token, ":", 2)
	if len(parts) != 2 {
		return 0, fmt.Errorf("bad timestamp %q (want mm:ss[.xx])", token)
	}
	min, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || min < 0 {
		return 0, fmt.Errorf("bad minutes in timestamp %q", token)
	}
	sec, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil || sec < 0 || sec >= 60 {
		return 0, fmt.Errorf("bad seconds in timestamp %q", token)
	}
	return time.Duration((min*60 + sec) * float64(time.Second)), nil
}

// stripWordTags removes enhanced word-level <mm:ss.xx> tags.
func stripWordTags(text string) string {
	if !strings.Contains(text, "<") {
		return text
	}
	var b strings.Builder
	depth := 0
	for _, r := range text {
		switch r {
		case '<':
			depth++
		case '>':
			if depth > 0 {
				depth--
				b.WriteByte(' ')
				continue
			}
			b.WriteRune(r)
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	// Collapse the whitespace runs the removed tags leave behind so the
	// overlay renderer sees one clean line of lyric text.
	return strings.Join(strings.Fields(b.String()), " ")
}

// ParseSRT parses SubRip .srt captions into ranged lyric cues:
//
//	1
//	00:00:01,000 --> 00:00:04,500
//	Hello world
//
// Block numbers are tolerated but not trusted; the timecode line is
// the authority. A malformed timecode is an error naming the block.
func ParseSRT(data []byte) ([]Cue, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	blocks := strings.Split(text, "\n\n")
	var cues []Cue
	for bi, block := range blocks {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		// Drop a leading counter line (an integer by the spec).
		if len(lines) > 0 && isIntLine(lines[0]) {
			lines = lines[1:]
		}
		if len(lines) == 0 || strings.TrimSpace(block) == "" {
			continue // blank block
		}
		start, end, err := parseSRTTimecode(lines[0])
		if err != nil {
			return nil, fmt.Errorf("srt block %d: %v", bi+1, err)
		}
		body := strings.Join(lines[1:], "\n")
		if strings.TrimSpace(body) == "" {
			continue // timecode without text carries no overlay
		}
		cues = append(cues, Cue{
			Start: start,
			End:   end,
			Text:  strings.TrimSpace(body),
			Kind:  CueLyric,
		})
	}
	return cues, nil
}

func isIntLine(s string) bool {
	_, err := strconv.Atoi(strings.TrimSpace(s))
	return err == nil
}

// parseSRTTimecode parses "HH:MM:SS,mmm --> HH:MM:SS,mmm".
func parseSRTTimecode(line string) (time.Duration, time.Duration, error) {
	parts := strings.SplitN(line, "-->", 2)
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("timecode line %q lacks \"-->\"", strings.TrimSpace(line))
	}
	start, err := parseSRTStamp(strings.TrimSpace(parts[0]))
	if err != nil {
		return 0, 0, err
	}
	end, err := parseSRTStamp(strings.TrimSpace(parts[1]))
	if err != nil {
		return 0, 0, err
	}
	if end < start {
		return 0, 0, fmt.Errorf("end %v precedes start %v", end, start)
	}
	return start, end, nil
}

// parseSRTStamp parses "HH:MM:SS,mmm" (also tolerating ".").
func parseSRTStamp(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if len(s) != 12 {
		return 0, fmt.Errorf("timecode %q is not HH:MM:SS,mmm", s)
	}
	if s[2] != ':' || s[5] != ':' {
		return 0, fmt.Errorf("timecode %q is not HH:MM:SS,mmm", s)
	}
	sep := s[8]
	if sep != ',' && sep != '.' {
		return 0, fmt.Errorf("timecode %q must separate millis with ',' or '.'", s)
	}
	hh, err1 := strconv.Atoi(s[0:2])
	mm, err2 := strconv.Atoi(s[3:5])
	ss, err3 := strconv.Atoi(s[6:8])
	ms, err4 := strconv.Atoi(s[9:12])
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return 0, fmt.Errorf("timecode %q has a non-numeric field", s)
	}
	if mm > 59 || ss > 59 || ms > 999 {
		return 0, fmt.Errorf("timecode %q has an out-of-range field", s)
	}
	total := float64(hh)*3600 + float64(mm)*60 + float64(ss) + float64(ms)/1000
	return time.Duration(total * float64(time.Second)), nil
}
