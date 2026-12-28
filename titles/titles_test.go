package titles

import (
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	for _, c := range [][3]string{
		{"Paper Garden", "Paper Garden", ""},
		{"paper garden (slowed + reverb)", "paper garden", "slowed · reverb"},
		{"Paper Garden [Super Slowed & Reverbed]", "Paper Garden", "super slowed · reverb"},
		{"Paper Garden - Sped Up", "Paper Garden", "sped up"},
		{"Paper Garden (Sped Up Version) [Free DL]", "Paper Garden", "sped up"},
		{"PAPER GARDEN (OUT NOW!!)", "PAPER GARDEN", ""},
		{"Paper Garden [OUT ON SPOTIFY]", "Paper Garden", ""},
		{"Paper Garden (Official Music Video)", "Paper Garden", ""},
		{"Paper Garden (Lyrics) [HD]", "Paper Garden", ""},
		{"Paper Garden (prod. somebody)", "Paper Garden", ""},
		{"Paper Garden 180 BPM", "Paper Garden", ""},
		{"Paper Garden (Nine Lamps Remix)", "Paper Garden (Nine Lamps Remix)", ""},
		{"Paper Garden (Remix)", "Paper Garden", "remix"},
		{"Paper Garden (Live at the Old Mill)", "Paper Garden (Live at the Old Mill)", ""},
		{"Paper Garden (Nine Lamps Remix) (Slowed)", "Paper Garden (Nine Lamps Remix)", "slowed"},
		{"Paper Garden (feat. Oda [Extended Mix])", "Paper Garden (feat. Oda)", "extended"},
		{"✙ 𝐏𝐀𝐏𝐄𝐑 𝐆𝐀𝐑𝐃𝐄𝐍 ✙ 🔥🔥", "PAPER GARDEN", ""},
		{"@nine.lamps Paper Garden", "Paper Garden", ""},
		{"Nine Lamps - Paper Garden", "Paper Garden", ""},
		{"NINE LAMPS – Paper Garden | Free Download", "Paper Garden", ""},
		{"Oda Vester - Paper Garden", "Oda Vester - Paper Garden", ""},
		{"Nine Lamps", "Nine Lamps", ""},
		{"紙の庭 (Slowed)", "紙の庭", "slowed"},
		{"नमस्ते", "नमस्ते", ""},
		{"Don’t (Go)", "Don’t (Go)", ""},
		{"8/12 (mira)paper2it", "8/12 (mira) paper2it", ""},
		{"88 Lanterns / 100", "88 Lanterns / 100", ""},
		{"Paper Garden SLOWED + REVERB", "Paper Garden", "slowed · reverb"},
		{"Paper Garden (Slowed) **REVERBED**", "Paper Garden REVERBED", "slowed"},
		{"Paper Garden (Slowed)@nine lamps", "Paper Garden lamps", "slowed"},
		{"Slowed Reverb", "Slowed Reverb", ""},
		{"Live", "Live", ""},
		{"Flip the Page", "Flip the Page", ""},
		{"(Out Now)", "(Out Now)", ""},
		{"(slowed)", "(slowed)", ""},
		{"@someone", "@someone", ""},
		{"🔥🔥🔥", "🔥🔥🔥", ""},
		{"❤️\u200d🔥", "❤️\u200d🔥", ""},
		{"👨\u200d👩\u200d👧", "👨\u200d👩\u200d👧", ""},
		{"Paper ((Garden", "Paper Garden", ""},
		{"a\u202eb\x1b\n c", "ab c", ""},
		{"", "", ""},
		// A song may be called like something that is usually left out.
		{"Nine Lamps - Live", "Live", ""},
		{"Nine Lamps - Clip", "Clip", ""},
		{"Nine Lamps - Old Song (Slowed)", "Old Song", "slowed"},
		{"Nine Lamps - Techno - Sped Up", "Techno", "sped up"},
		{"Nine Lamps - Free Download", "Nine Lamps - Free Download", ""},
		{"Nine Lamps - Slowed Reverb", "Slowed Reverb", ""},
		{"Nine Lamps (Live)", "Nine Lamps (Live)", ""},
		{"Paper Garden (Out on the Water)", "Paper Garden (Out on the Water)", ""},
		{"Paper Garden (Out on all platforms)", "Paper Garden", ""},
		{"I ♥ U", "I ♥ U", ""},
		{"I ❤️ U ❤️", "I ❤ U", ""},
		{"F**k It", "F**k It", ""},
		{"4 * 4", "4 * 4", ""},
		{"20°C", "20°C", ""},
	} {
		if name, version := Clean(c[0], "Nine Lamps"); name != c[1] || version != c[2] {
			t.Errorf("%q: %q and %q, not %q and %q", c[0], name, version, c[1], c[2])
		}
	}
}

func FuzzClean(f *testing.F) {
	for _, s := range []string{"a (b [c) d]", "((((", "x - slowed - slowed", "\xff(\xfe)", "- -", open + shut} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		name, version := Clean(s, "a")
		if strings.TrimSpace(s) != "" && name == "" {
			t.Errorf("%q leaves nothing", s)
		}
		if strings.Contains(name+version, open) && !strings.Contains(s, open) {
			t.Errorf("%q leaves a mark: %q", s, name)
		}
	})
}
