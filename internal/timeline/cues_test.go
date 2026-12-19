package timeline

// cues_test.go — golden parses and fail-closed malformed-input cases
// for the .lrc / .srt cue parsers.

import (
	"reflect"
	"testing"
	"time"
)

func TestParseLRCStandard(t *testing.T) {
	input := []byte("[ti:Test Song]\n" +
		"[00:01.00]First line\n" +
		"[00:04.50][00:08]Repeated stamp line\n" +
		"[00:12.250]Tail stamp\n")
	cues, err := ParseLRC(input)
	if err != nil {
		t.Fatal(err)
	}
	want := []Cue{
		{Start: 1 * time.Second, Text: "First line", Kind: CueLyric},
		{Start: 4500 * time.Millisecond, Text: "Repeated stamp line", Kind: CueLyric},
		{Start: 8 * time.Second, Text: "Repeated stamp line", Kind: CueLyric},
		{Start: 12250 * time.Millisecond, Text: "Tail stamp", Kind: CueLyric},
	}
	if !reflect.DeepEqual(cues, want) {
		t.Fatalf("cues = %+v, want %+v", cues, want)
	}
}

func TestParseLRCEnhancedWordTagsStripped(t *testing.T) {
	cues, err := ParseLRC([]byte("[00:05.00]<00:05.00>Hel<00:05.50>lo <00:06.00>world"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 1 || cues[0].Text != "Hel lo world" {
		t.Fatalf("enhanced tags not stripped: %+v", cues)
	}
}

func TestParseLRCErrorsFailClosed(t *testing.T) {
	cases := map[string][]byte{
		"unclosed bracket":  []byte("[00:01.00First line"),
		"bad minutes":       []byte("[xx:01.00]text"),
		"seconds over 59":   []byte("[00:99.00]text"),
		"non-numeric stamp": []byte("[00:0a.00]text"),
	}
	for name, input := range cases {
		if _, err := ParseLRC(input); err == nil {
			t.Errorf("%s: expected an error, got nil", name)
		}
	}
}

func TestParseSRTStandard(t *testing.T) {
	input := []byte("1\n00:00:01,000 --> 00:00:04,500\nHello world\n\n" +
		"2\n00:00:05,000 --> 00:00:07,250\nSecond | caption\n\n")
	cues, err := ParseSRT(input)
	if err != nil {
		t.Fatal(err)
	}
	want := []Cue{
		{Start: 1 * time.Second, End: 4500 * time.Millisecond, Text: "Hello world", Kind: CueLyric},
		{Start: 5 * time.Second, End: 7250 * time.Millisecond, Text: "Second | caption", Kind: CueLyric},
	}
	if !reflect.DeepEqual(cues, want) {
		t.Fatalf("cues = %+v, want %+v", cues, want)
	}
}

func TestParseSRTDottedMillisAndCounterlessBlocks(t *testing.T) {
	cues, err := ParseSRT([]byte("00:00:01.000 --> 00:00:02.000\nno counter line"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cues) != 1 || cues[0].Start != time.Second || cues[0].End != 2*time.Second {
		t.Fatalf("dotted millis / counterless block wrong: %+v", cues)
	}
}

func TestParseSRTErrorsFailClosed(t *testing.T) {
	cases := map[string][]byte{
		"missing arrow":    []byte("1\n00:00:01,000 00:00:04,000\ntext"),
		"bad hours":        []byte("1\nab:00:01,000 --> 00:00:04,000\ntext"),
		"end before start": []byte("1\n00:00:04,000 --> 00:00:01,000\ntext"),
		"millis over 999":  []byte("1\n00:00:01,1234 --> 00:00:04,000\ntext"),
	}
	for name, input := range cases {
		if _, err := ParseSRT(input); err == nil {
			t.Errorf("%s: expected an error, got nil", name)
		}
	}
}

func TestParseSRTEmptyInput(t *testing.T) {
	cues, err := ParseSRT([]byte(""))
	if err != nil || len(cues) != 0 {
		t.Fatalf("empty input = %v, %v", cues, err)
	}
}
