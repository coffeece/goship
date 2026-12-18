package cli

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/coffeece/goship/internal/portal"
)

type testClock struct{ t time.Time }

func (c *testClock) now() time.Time          { return c.t }
func (c *testClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestProgress(mode progressMode) (*progress, *strings.Builder, *testClock) {
	out := &strings.Builder{}
	clk := &testClock{t: time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)}
	p := &progress{out: out, mode: mode, width: 60, now: clk.now}
	p.began = clk.now()
	return p, out, clk
}

func send(t *testing.T, p *progress, events ...portal.ReleaseEvent) {
	t.Helper()
	for _, ev := range events {
		if err := p.Event(ev); err != nil {
			t.Fatal(err)
		}
	}
}

func stepEv(step, state, detail string) portal.ReleaseEvent {
	return portal.ReleaseEvent{Type: "step", Step: step, State: state, Detail: detail}
}

func outputEv(step, data string) portal.ReleaseEvent {
	return portal.ReleaseEvent{Type: "output", Step: step, Data: data}
}

func TestPlainProgressIsOneLinePerChange(t *testing.T) {
	p, out, clk := newTestProgress(modePlain)
	p.Header("Deploying quake · Dockerfile")

	p.Begin("upload")
	clk.advance(600 * time.Millisecond)
	p.Done("upload", "1.4 MB")
	send(t, p, stepEv("build", "start", ""), outputEv("build", "#1 load\n"))
	clk.advance(9100 * time.Millisecond)
	send(t, p, stepEv("build", "done", "image v7"), stepEv("release", "start", ""),
		stepEv("release", "progress", "waiting for health check"))
	clk.advance(18400 * time.Millisecond)
	send(t, p, stepEv("release", "done", "1/1 units healthy"), stepEv("route", "start", ""))
	clk.advance(300 * time.Millisecond)
	p.Finish(nil)
	p.Summary("https://quake.example")

	want := `Deploying quake · Dockerfile
→ Upload
✓ Upload 1.4 MB (0.6s)
→ Build
✓ Build image v7 (9.1s)
→ Release
✓ Release 1/1 units healthy (18s)
→ Route
✓ Route (0.3s)
https://quake.example
`
	if out.String() != want {
		t.Errorf("output:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestPlainProgressPrintsTheFailingStepInFull(t *testing.T) {
	p, out, _ := newTestProgress(modePlain)
	send(t, p,
		stepEv("build", "start", ""),
		outputEv("build", "#5 RUN go build ./...\n#5 0.812 ./main.go:12:2: undefined: foo\n"),
	)
	p.Finish(errors.New("deploy failed"))

	got := out.String()
	if !strings.Contains(got, "✗ Build (0.0s)\n\n    #5 RUN go build ./...\n    #5 0.812 ./main.go:12:2: undefined: foo\n\n") {
		t.Errorf("output:\n%s", got)
	}
	if strings.Contains(got, "Release") {
		t.Errorf("no step after the failing one should appear:\n%s", got)
	}
}

func TestProgressWithAnOlderAPIShowsWhatItSaid(t *testing.T) {
	for _, err := range []error{nil, errors.New("deploy failed")} {
		p, out, _ := newTestProgress(modePlain)
		p.Begin("upload")
		p.Done("upload", "1 KB")
		send(t, p, outputEv("", "---> building\n"))
		p.Finish(err)
		if !strings.Contains(out.String(), "---> building\n") {
			t.Errorf("err=%v: the untagged output was lost:\n%s", err, out.String())
		}
	}
}

func TestVerboseProgressPassesEveryLineThrough(t *testing.T) {
	p, out, _ := newTestProgress(modeVerbose)
	send(t, p, stepEv("build", "start", ""), outputEv("build", "#1 load\n"))
	if out.String() != "#1 load\n" {
		t.Errorf("output = %q, want the raw line and no step rows", out.String())
	}
	p.Finish(errors.New("x"))
	if strings.Contains(out.String(), "✗") {
		t.Errorf("verbose should leave failure reporting to the error: %q", out.String())
	}
}

func TestProgressKeepsOnlyTheLastLinesOfAStep(t *testing.T) {
	p, _, _ := newTestProgress(modePlain)
	send(t, p, stepEv("build", "start", ""))
	for range maxStepLines + 10 {
		send(t, p, outputEv("build", "line\n"))
	}
	if n := len(p.steps[0].lines); n != maxStepLines {
		t.Errorf("kept %d lines, want %d", n, maxStepLines)
	}
}

func TestProgressAttributesAPartialLineToItsOwnStep(t *testing.T) {
	p, _, _ := newTestProgress(modePlain)
	send(t, p,
		stepEv("build", "start", ""),
		outputEv("build", "foo"),
		stepEv("build", "done", ""),
		stepEv("release", "start", ""),
		outputEv("release", "bar\n"),
	)
	if got := p.steps[0].lines; len(got) != 1 || got[0] != "foo" {
		t.Errorf("build lines = %v, want [\"foo\"]", got)
	}
	if got := p.steps[1].lines; len(got) != 1 || got[0] != "bar" {
		t.Errorf("release lines = %v, want [\"bar\"]", got)
	}
}

func TestProgressMarksFailureAfterTheLastStepWhenNoneIsRunning(t *testing.T) {
	p, out, _ := newTestProgress(modePlain)
	send(t, p, stepEv("build", "start", ""), outputEv("build", "#1 load\n"), stepEv("build", "done", "image v7"))
	p.Finish(errors.New("x"))

	got := out.String()
	if !strings.Contains(got, "✓ Build image v7") {
		t.Errorf("missing the success row for the finished step:\n%s", got)
	}
	if !strings.Contains(got, "✗ Failed after Build\n\n    #1 load\n") {
		t.Errorf("missing the failure marker for the last step:\n%s", got)
	}
}

func TestFmtDuration(t *testing.T) {
	cases := map[time.Duration]string{
		600 * time.Millisecond:   "0.6s",
		9100 * time.Millisecond:  "9.1s",
		18400 * time.Millisecond: "18s",
		65 * time.Second:         "1m05s",
	}
	for d, want := range cases {
		if got := fmtDuration(d); got != want {
			t.Errorf("fmtDuration(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestLiveFrameShowsTheRunningStepAndItsTail(t *testing.T) {
	p, _, clk := newTestProgress(modeLive)
	send(t, p, stepEv("build", "start", ""))
	send(t, p, outputEv("build", "one\ntwo\n\nthree\nfour\n"))
	clk.advance(2 * time.Second)

	f := p.frame()
	if len(f) != 4 {
		t.Fatalf("frame = %q, want the row and a 3-line tail", f)
	}
	if !strings.HasPrefix(f[0], "  ⠋ Build") || !strings.HasSuffix(f[0], "2.0s") {
		t.Errorf("row = %q", f[0])
	}
	for i, want := range []string{"two", "three", "four"} {
		if f[i+1] != "      │ "+want {
			t.Errorf("tail[%d] = %q, want %q", i, f[i+1], want)
		}
	}
}

func TestLiveFrameTruncatesToTheTerminal(t *testing.T) {
	p, _, _ := newTestProgress(modeLive)
	send(t, p, stepEv("build", "start", ""), outputEv("build", strings.Repeat("x", 200)+"\n"))
	for _, l := range p.frame() {
		if n := len([]rune(l)); n > p.width-1 {
			t.Errorf("line of %d runes on a %d-column terminal: %q", n, p.width, l)
		}
	}
}

func TestLiveFrameNeverWrapsOnANarrowTerminal(t *testing.T) {
	p, _, _ := newTestProgress(modeLive)
	p.width = 30
	send(t, p, stepEv("build", "start", ""),
		stepEv("build", "progress", "waiting for health check on every unit"))

	for _, l := range p.frame() {
		if n := len([]rune(l)); n > p.width-1 {
			t.Errorf("line of %d runes on a %d-column terminal: %q", n, p.width, l)
		}
	}
}

func TestLiveProgressLeavesFinishedStepsAndNoLiveArea(t *testing.T) {
	p, out, _ := newTestProgress(modeLive)
	send(t, p, stepEv("build", "start", ""), outputEv("build", "#1 load\n"), stepEv("build", "done", "image v7"))
	p.Finish(nil)

	if f := p.frame(); len(f) != 0 {
		t.Errorf("live area still drawn: %q", f)
	}
	if !strings.Contains(out.String(), "✓ Build") || !strings.Contains(out.String(), "image v7") {
		t.Errorf("output = %q", out.String())
	}
}

// A multi-process release from an API that starts it once per process, or
// re-deploys a process while undoing a failure: still one Release row, and
// the reason for the failure stays in it.
func TestProgressKeepsOneRowForAStepThatStartsAgain(t *testing.T) {
	p, out, _ := newTestProgress(modePlain)
	send(t, p,
		stepEv("release", "start", ""),
		outputEv("release", "---- Updating units [web] [version 3] ----\n"),
		stepEv("release", "start", ""),
		outputEv("release", "**** HEALTHCHECK TIMEOUT OF 5M0S EXCEEDED ****\n"),
		stepEv("release", "start", ""),
		outputEv("release", " ---> All units ready\n"),
	)
	p.Finish(errors.New("deploy failed"))

	got := out.String()
	if n := strings.Count(got, "→ Release"); n != 1 {
		t.Errorf("%d Release rows:\n%s", n, got)
	}
	if strings.Contains(got, "✓ Release") || !strings.Contains(got, "✗ Release") {
		t.Errorf("the failing release is not the failed row:\n%s", got)
	}
	if !strings.Contains(got, "    **** HEALTHCHECK TIMEOUT OF 5M0S EXCEEDED ****\n") {
		t.Errorf("the reason was not printed:\n%s", got)
	}
}

// A dropped connection says nothing about how the release went: it keeps
// running on the other side.
func TestProgressLeavesTheRunningStepOpenWhenTheStreamIsCut(t *testing.T) {
	for _, mode := range []progressMode{modePlain, modeLive} {
		p, out, _ := newTestProgress(mode)
		send(t, p, stepEv("release", "start", ""), outputEv("release", "waiting\n"))
		p.Finish(portal.ErrStreamCut)
		if strings.Contains(out.String(), "✗") {
			t.Errorf("mode %d: the release was marked failed:\n%s", mode, out.String())
		}
	}
}

func TestProgressWithAnOlderAPIPrintsItsOutputAsItArrives(t *testing.T) {
	for _, mode := range []progressMode{modePlain, modeLive} {
		p, out, _ := newTestProgress(mode)
		p.Begin("upload")
		p.Done("upload", "1 KB")
		send(t, p, outputEv("", "---> building\n"))
		if !strings.Contains(out.String(), "---> building\n") {
			t.Errorf("mode %d: the output waits for the end:\n%s", mode, out.String())
		}
		p.Finish(errors.New("deploy failed"))
		if n := strings.Count(out.String(), "---> building"); n != 1 {
			t.Errorf("mode %d: printed %d times:\n%s", mode, n, out.String())
		}
	}
}

func TestLiveTailCannotWrapOrInjectEscapes(t *testing.T) {
	p, _, _ := newTestProgress(modeLive)
	send(t, p, stepEv("build", "start", ""),
		outputEv("build", "\x1b[32mok\x1b[0m\tdone\x07\n50%\r100%\n"))
	f := p.frame()
	if len(f) != 3 {
		t.Fatalf("frame = %q", f)
	}
	if f[1] != "      │ ok      done" {
		t.Errorf("tail[0] = %q", f[1])
	}
	if f[2] != "      │ 100%" {
		t.Errorf("tail[1] = %q", f[2])
	}
}

// Billing is a line above the summary, so the address stays the last one;
// with nothing to say it prints nothing.
func TestBillingLineComesBeforeTheAddress(t *testing.T) {
	const note = "Billing starts when the trial ends on 2 Jan 2099."
	for _, tc := range []struct {
		name string
		mode progressMode
		want string
	}{
		{"plain", modePlain, note + "\nhttps://quake.example\n"},
		{"verbose", modeVerbose, note + "\n\n\u2713 https://quake.example\n"},
		{"live", modeLive, "\n  " + note + "\n\n  \u2192 https://quake.example   0.0s\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, out, _ := newTestProgress(tc.mode)
			p.Billing(note)
			p.Summary("https://quake.example")
			if out.String() != tc.want {
				t.Errorf("output = %q, want %q", out.String(), tc.want)
			}

			p, out, _ = newTestProgress(tc.mode)
			p.Billing("")
			if out.String() != "" {
				t.Errorf("an empty note printed %q", out.String())
			}
		})
	}
}

// Bidirectional controls would reorder what the person reads.
func TestLiveTailDropsBidiControls(t *testing.T) {
	p, _, _ := newTestProgress(modeLive)
	send(t, p, stepEv("build", "start", ""),
		outputEv("build", "abc\u202edef\u2066g\u2069\u200eh\u200f\u061ci\u202aj\u202ck\n"))
	f := p.frame()
	if len(f) != 2 || f[1] != "      │ abcdefghijk" {
		t.Errorf("frame = %q", f)
	}
}

// A cluster's stage titles are longer than a deploy's: its rows pad to the
// longest so the durations line up.
func TestLiveRowsOfAClusterLineUp(t *testing.T) {
	p := newClusterProgress(&strings.Builder{}, false)
	p.mode = modeLive
	for _, stage := range []string{"waiting_server", "checking_server", "installing_build", "measuring"} {
		p.Begin(stage)
		p.Done(stage, "")
	}
	var widths []int
	for _, s := range p.steps {
		row := p.liveRow(s)
		widths = append(widths, len([]rune(row))-len([]rune(fmtDuration(s.end.Sub(s.start)))))
	}
	for _, w := range widths[1:] {
		if w != widths[0] {
			t.Fatalf("durations start at different columns: %v", widths)
		}
	}
}

// A deploy's rows keep the 12-column title.
func TestLiveRowsOfADeployAreUnchanged(t *testing.T) {
	p, _, clk := newTestProgress(modeLive)
	send(t, p, stepEv("build", "start", ""))
	clk.advance(2 * time.Second)
	send(t, p, stepEv("build", "done", "image v7"))
	if got, want := p.liveRow(p.steps[0]), "  ✓ Build        image v7                       2.0s"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
}

// Below a block of its own, the view is set off by one blank line, on a
// terminal (where it always leaves one) and anywhere else.
func TestProgressBelowABlockLeavesOneBlankLine(t *testing.T) {
	for _, tc := range []struct {
		mode progressMode
		want string
	}{
		{modePlain, "\n→ Waiting for your server\n"},
		{modeLive, "\n  ⠋ Waiting for your server"},
	} {
		p, out, _ := newTestProgress(tc.mode)
		p.gap = true
		p.Begin("waiting_server")
		if got := out.String(); !strings.HasPrefix(got, tc.want) {
			t.Errorf("mode %d: %q, want it to start with %q", tc.mode, got, tc.want)
		}
	}
}
