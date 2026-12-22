package subtitle

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const ms = time.Millisecond

func parse(t *testing.T, s string, fps float64) *File {
	t.Helper()
	f, err := Parse([]byte(s), fps)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return f
}

func TestFormats(t *testing.T) {
	want := []Cue{
		{Start: 1000 * ms, End: 3000 * ms, Text: "Halo.\nApa kabar?"},
		{Start: 5000 * ms, End: 7000 * ms, Text: "Baik."},
	}
	cases := map[string]string{
		"srt":              "1\n00:00:01,000 --> 00:00:03,000\nHalo.\nApa kabar?\n\n2\n00:00:05,000 --> 00:00:07,000\nBaik.\n",
		"srt crlf bom":     "\ufeff1\r\n00:00:01,000 --> 00:00:03,000\r\nHalo.\r\nApa kabar?\r\n\r\n2\r\n00:00:05,000 --> 00:00:07,000\r\nBaik.",
		"srt no blank":     "1\n00:00:01,000 --> 00:00:03,000\nHalo.\nApa kabar?\n2\n00:00:05,000 --> 00:00:07,000\nBaik.",
		"srt out of order": "2\n00:00:05,000 --> 00:00:07,000\nBaik.\n\n1\n00:00:01,000 --> 00:00:03,000\nHalo.\nApa kabar?\n",
		"vtt":              "WEBVTT\n\n00:01.000 --> 00:03.000 align:start\nHalo.\nApa kabar?\n\n00:05.000 --> 00:07.000\nBaik.\n",
		"microdvd":         "{25}{75}Halo.|Apa kabar?\n{125}{175}Baik.\n",
		"microdvd own fps": "{1}{1}50\n{50}{150}Halo.|Apa kabar?\n{250}{350}{c:$ff}Baik.\n",
		"mpl2":             "[10][30]Halo.|Apa kabar?\n[50][70]Baik.\n",
		"subviewer":        "[INFORMATION]\n[TITLE]x\n[END INFORMATION]\n\n00:00:01.00,00:00:03.00\nHalo.[br]Apa kabar?\n\n00:00:05.00,00:00:07.00\nBaik.\n",
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			got := parse(t, in, 25).Cues
			if len(got) != len(want) {
				t.Fatalf("got %d cues: %+v", len(got), got)
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("cue %d: got %+v, want %+v", i, got[i], want[i])
				}
			}
		})
	}
}

func TestTMPlayerGetsEndTimes(t *testing.T) {
	c := parse(t, "00:00:01:Halo.|Apa kabar?\n00:00:02:Baik.\n00:01:00:Selesai.\n", 0).Cues
	if len(c) != 3 || c[0].End != 2*time.Second || c[1].End <= c[1].Start || c[1].End > 8*time.Second {
		t.Fatalf("%+v", c)
	}
}

func TestNumberInTextIsKept(t *testing.T) {
	c := parse(t, "1\n00:00:01,000 --> 00:00:03,000\n1984\n\n2\n00:00:05,000 --> 00:00:07,000\nOK\n", 0).Cues
	if c[0].Text != "1984" {
		t.Fatalf("got %q", c[0].Text)
	}
}

func TestSRTRoundTrip(t *testing.T) {
	f := parse(t, "1\n00:00:01,000 --> 00:00:03,000\n<i>Halo</i>\n\n2\n01:02:03,456 --> 01:02:05,000\nBaik.\n", 0)
	for i := range f.Cues {
		f.Cues[i].Start += -1500 * ms
		f.Cues[i].End += -1500 * ms
	}
	want := "\ufeff1\r\n00:00:00,000 --> 00:00:01,500\r\n<i>Halo</i>\r\n\r\n2\r\n01:02:01,956 --> 01:02:03,500\r\nBaik.\r\n\r\n"
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
	if f.Ext() != ".srt" {
		t.Fatal(f.Ext())
	}
}

func TestCueBeforeStartIsDropped(t *testing.T) {
	f := parse(t, "1\n00:00:01,000 --> 00:00:02,000\nIklan\n\n2\n00:00:05,000 --> 00:00:07,000\nBaik.\n", 0)
	for i := range f.Cues {
		f.Cues[i].Start -= 3 * time.Second
		f.Cues[i].End -= 3 * time.Second
	}
	got := string(f.Bytes())
	if strings.Contains(got, "Iklan") || !strings.HasPrefix(got, "\ufeff1\r\n00:00:02,000 --> 00:00:04,000") {
		t.Fatalf("%q", got)
	}
}

func TestASSChangesOnlyTimes(t *testing.T) {
	src := "[Script Info]\nTitle: x\nPlayResX: 1920\n\n[V4+ Styles]\nFormat: Name, Fontname\nStyle: Default,Arial\n\n[Events]\n" +
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Comment: 0,0:00:00.00,0:00:01.00,Default,,0,0,0,,note\n" +
		"Dialogue: 0,0:00:01.00,0:00:03.50,Default,,0,0,0,,{\\pos(1,2)}Halo, apa kabar?\\NBaik, terima kasih.\n"
	f := parse(t, src, 0)
	if len(f.Cues) != 1 || f.Ext() != ".ass" {
		t.Fatalf("%+v %s", f.Cues, f.Ext())
	}
	f.Cues[0].Start += 90 * time.Second
	f.Cues[0].End += 90 * time.Second
	want := "\ufeff" + strings.ReplaceAll(strings.Replace(src, "0:00:01.00,0:00:03.50", "0:01:31.00,0:01:33.50", 1), "\n", "\r\n")
	if got := string(f.Bytes()); got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestEncodings(t *testing.T) {
	body := "1\n00:00:01,000 --> 00:00:03,000\nCaf%s\n"
	cp1252 := []byte(strings.Replace(body, "%s", "\xe9", 1))
	utf16 := []byte{0xff, 0xfe}
	for _, r := range strings.Replace(body, "%s", "é", 1) {
		utf16 = append(utf16, byte(r), byte(r>>8))
	}
	for name, in := range map[string][]byte{"cp1252": cp1252, "utf16": utf16} {
		f, err := Parse(in, 0)
		if err != nil || f.Cues[0].Text != "Café" {
			t.Errorf("%s: %v %+v", name, err, f)
		}
	}
}

func TestUnsupported(t *testing.T) {
	for name, in := range map[string]string{"vobsub": "\x00\x00\x01\xba\x44", "empty": "", "prose": "just a readme\nwith text"} {
		if _, err := Parse([]byte(in), 0); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestLanguage(t *testing.T) {
	for want, text := range map[string]string{
		"ind": "Aku tidak takut dengan robot itu.\nApa yang kau mau?",
		"eng": "I am not afraid of the robot.\nWhat do you want?",
		"und": "Je n'ai pas peur du robot.\nQu'est-ce que tu veux ?",
	} {
		if got := parse(t, "1\n00:00:01,000 --> 00:00:03,000\n"+text, 0).Language(); got != want {
			t.Errorf("%q: got %s, want %s", text, got, want)
		}
	}
}

func TestImpossibleTimesAreIgnored(t *testing.T) {
	const good = "1\n00:00:01,000 --> 00:00:03,000\nHalo\n\n"
	for name, junk := range map[string]string{
		"srt":      good + "2\n99:59:59,000 --> 99:59:59,999\nIklan\n",
		"microdvd": "{25}{75}Halo\n{999999999999999999}{9999999999999999999}Iklan\n",
	} {
		if c := parse(t, junk, 25).Cues; len(c) != 1 || c[0].Text != "Halo" {
			t.Errorf("%s: %+v", name, c)
		}
	}
}
