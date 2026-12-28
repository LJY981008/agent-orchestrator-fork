package controllers

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// oldLatestMessageLine is latestMessageLine as it was before #246, kept as the
// rule ladoLatestMessageLine must match: it cleans and splits the whole text.
func oldLatestMessageLine(text string) string {
	for _, line := range strings.Split(domain.SanitizeControlChars(text), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			continue
		}
		line = strings.TrimLeft(line, "#>*-+ \t")
		line = strings.NewReplacer("**", "", "__", "", "`", "").Replace(line)
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			continue
		}
		return domain.CapSingleLine(line, latestMessageMaxRunes-1)
	}
	return ""
}

func assertLatestMessageMatchesOld(t *testing.T, name, in string) {
	t.Helper()
	if got, want := ladoLatestMessageLine(in), oldLatestMessageLine(in); got != want {
		t.Errorf("%s (len %d): ladoLatestMessageLine = %q, old rule = %q", name, len(in), got, want)
	}
}

// The bytes around each place a long line's head is cut.
var ladoMessageCutEdges = []int{ladoMessageLineWindow, 2 * ladoMessageLineWindow, 4 * ladoMessageLineWindow}

func TestLadoLatestMessageLineMatchesOldRule(t *testing.T) {
	cases := map[string]string{
		"empty":                   "",
		"blank lines":             "\n\n  \n",
		"long blank lines":        strings.Repeat(" \t\r\n", 3000) + "## after the **blank** lines",
		"one long blank line":     strings.Repeat(" ", 5000) + "after the spaces",
		"long newlines only":      strings.Repeat("\n", 5000),
		"long fence line":         "```" + strings.Repeat("go ", 3000) + "\nthe text after",
		"long indented fence":     strings.Repeat(" ", 3000) + "```" + strings.Repeat("x", 3000) + "\nnext",
		"fences around a block":   "```go\n" + strings.Repeat("func x() {}\n", 400) + "```\nend",
		"long marker run":         strings.Repeat("#>*-+ ", 2000) + "title",
		"long marker run only":    strings.Repeat("#>*-+ ", 2000),
		"very long line":          strings.Repeat("a", 1<<20),
		"very long hangul line":   strings.Repeat("긴 본문 ", 100000),
		"very long emoji line":    strings.Repeat("😀", 1<<17),
		"long control run":        strings.Repeat("\x00\x1b\u0085", 3000) + "after controls",
		"long emphasis run":       strings.Repeat("**__`", 2000) + "word",
		"long invalid bytes":      strings.Repeat("\x80", 5000) + " tail",
		"invalid then text":       "\xff\xfe" + strings.Repeat("b", 5000),
		"cut lead byte":           strings.Repeat("\xe2\x82", 3000),
		"nbsp separated":          strings.Repeat("a\u00a0", 3000),
		"carriage returns inside": strings.Repeat("ab\rcd ", 1000),
	}
	for _, runes := range []int{158, 159, 160, 161, 162, 163} {
		line := strings.Repeat("가", runes)
		cases[fmt.Sprintf("line of %d runes", runes)] = line
		for _, pad := range []int{0, 700, 860, 861, 862, 863, 864, 900, 1020, 1900, 2040} {
			cases[fmt.Sprintf("line of %d runes after %d spaces", runes, pad)] = strings.Repeat(" ", pad) + line + " **tail**"
		}
	}
	for name, in := range cases {
		assertLatestMessageMatchesOld(t, name, in)
	}

	// Every body put so that a window ends inside or right after it: a
	// multi-byte rune, an emphasis marker, a control character, invalid UTF-8.
	bodies := []string{"가", "😀", "**", "__", "*", "_", "`", "```", " **", " __ ", "\x00", "\x1b[0m", "\u0085", "\u00a0",
		"\u2003", " \u2003", " \u00a0", "\r", "\xff", "\x80\x80", "\xe2\x82", "\xf0\x9f\x98", "# ", "> - ", "a **b", "a __ b", "  ** x"}
	// What follows the body: more of the line, its end, or a next line, so
	// the whole line can be shorter than its head reads.
	tails := []string{"x **y** z", "", "  ", "**", " `` ", "\nnext line", " __\n"}
	for _, edge := range ladoMessageCutEdges {
		for _, body := range bodies {
			for shift := -8; shift <= 8; shift++ {
				for _, fill := range []string{"a", " ", "a ", "가", "*", "#"} {
					n := edge + shift - len(body)
					if n < 0 {
						continue
					}
					head := strings.Repeat(fill, n/len(fill)+1)[:n]
					assertLatestMessageMatchesOld(t, "edge", head+body+strings.Repeat(body+"x ", 200))
				}
				// Exactly the runes around latestMessageMaxRunes before the
				// body, the rest of the head being spaces.
				for _, runes := range []int{157, 158, 159, 160, 161, 162, 163} {
					text := strings.Repeat("w", runes)
					pad := edge + shift - len(text) - len(body)
					if pad < 0 {
						continue
					}
					for _, tail := range tails {
						assertLatestMessageMatchesOld(t, "edge runes", strings.Repeat(" ", pad)+text+body+tail)
					}
				}
			}
		}
	}

	rng := rand.New(rand.NewSource(246))
	for i := 0; i < 3000; i++ {
		assertLatestMessageMatchesOld(t, "random", ladoRandomMessage(rng))
	}
}

var ladoMessagePieces = []string{
	" ", " ", "  ", "\t", "\n", "\r\n", "`", "```", "*", "**", "***", "_", "__", "#", ">", "-", "+",
	"a", "word", "Fix", "가", "가나다", "😀", "é", "\x00", "\x1b", "\x7f", "\u0085", "\u009f", "\u00a0", "\u2003",
	"\r", "\v", "\xff", "\x80", "\xe2\x82", "\xf0\x9f\x98", "\xc3",
}

// ladoRandomMessage is a random body of the pieces a stored prompt's first line
// could start with, often led by padding so a window's end lands in it.
func ladoRandomMessage(rng *rand.Rand) string {
	var b strings.Builder
	if rng.Intn(2) == 0 {
		fill := []string{" ", "\n", "#", "*", "\x00", "`` ", " \t"}[rng.Intn(7)]
		edge := ladoMessageCutEdges[rng.Intn(len(ladoMessageCutEdges))]
		b.WriteString(strings.Repeat(fill, (edge-rng.Intn(400))/len(fill)))
	}
	pieces := 20 + rng.Intn(1500)
	for range pieces {
		b.WriteString(ladoMessagePieces[rng.Intn(len(ladoMessagePieces))])
	}
	return b.String()
}

func FuzzLadoLatestMessageLine(f *testing.F) {
	for _, seed := range []string{
		"", "## Done\n\nAll **green** now", "```go\nfunc x() {}\n```", "> - Fixed `ao report`   spacing",
		strings.Repeat(" ", 1020) + "가나다 **b", strings.Repeat("a ", 600) + "\xe2\x82", "\x1b[31mred\x1b[0m",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		// A fuzzed body is short, so pad it to reach the windows too.
		for _, pad := range []int{0, ladoMessageLineWindow - 1 - len(in)/2, ladoMessageLineWindow - 170} {
			if pad < 0 {
				pad = 0
			}
			assertLatestMessageMatchesOld(t, "fuzz", strings.Repeat(" ", pad)+in+strings.Repeat(in, 4))
		}
	})
}

// A long body costs a window's worth of work and memory, not its own size.
// Named without LatestMessage so the focused -race command
// (-run 'LatestMessage|OmittedPrompts') leaves out its timed benchmarks.
func TestLadoMessageLineAllocationBound(t *testing.T) {
	const limit = 64 << 10
	for name, in := range map[string]string{
		"one 1MB line":              strings.Repeat("가나다 **라** ", (1<<20)/20),
		"short first line then 1MB": "## Short title\n" + strings.Repeat("b", 1<<20),
	} {
		var got string
		res := testing.Benchmark(func(b *testing.B) {
			for b.Loop() {
				got = ladoLatestMessageLine(in)
			}
		})
		if got == "" {
			t.Fatalf("%s: empty line", name)
		}
		if per := res.AllocedBytesPerOp(); per >= limit {
			t.Errorf("%s: %d bytes allocated per call, want < %d", name, per, limit)
		}
	}
}
