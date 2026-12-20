package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coffeece/goship/internal/portal"
	"golang.org/x/term"
)

// stepTitles are the steps a deploy or rollback shows, in the reader's words.
// build, release and route come from the API; the others are the CLI's own.
var stepTitles = map[string]string{
	"create":    "Create",
	"variables": "Variables",
	"upload":    "Upload",
	"build":     "Build",
	"release":   "Release",
	"route":     "Route",

	// A cluster's installation stages, in the dashboard's words.
	"creating_machine": "Creating the machine",
	"waiting_ssh":      "Waiting for SSH",
	"waiting_server":   "Waiting for your server",
	"checking_server":  "Checking the server",
	"installing_k3s":   "Installing Kubernetes",
	"installing_build": "Installing the build service",
	"testing_ports":    "Testing the connection",
	"registering":      "Registering with GoShip",
	"measuring":        "Measuring capacity",

	// A Kubernetes cluster the provider runs: its installation, then a scale.
	"creating_cluster":    "Creating the cluster",
	"connecting":          "Connecting to the cluster",
	"installing_platform": "Installing GoShip's services",
	"waiting_address":     "Waiting for the public address",
	"changing_nodes":      "Changing the nodes",
	"waiting_cluster":     "Waiting for the cluster",
}

// clusterStages are the stages a cluster's installation or scale can show.
var clusterStages = []string{"creating_machine", "waiting_ssh", "waiting_server", "checking_server",
	"creating_cluster", "connecting", "installing_platform", "waiting_address",
	"installing_k3s", "installing_build", "testing_ports", "registering", "measuring",
	"changing_nodes", "waiting_cluster"}

// minTitleWidth is the columns a step's title takes in a live row.
const minTitleWidth = 12

const (
	// maxStepLines is how much of a step's output is kept to print should it
	// fail.
	maxStepLines = 2000
	tailLines    = 3
)

type stepState int

const (
	stepRunning stepState = iota
	stepDone
	stepFailed
)

type step struct {
	key, detail string
	state       stepState
	start, end  time.Time
	lines       []string
}

func (s *step) title() string {
	if t, ok := stepTitles[s.key]; ok {
		return t
	}
	return s.key
}

func (s *step) add(line string) {
	s.lines = append(s.lines, line)
	if len(s.lines) > maxStepLines {
		s.lines = s.lines[len(s.lines)-maxStepLines:]
	}
}

type progressMode int

const (
	modePlain progressMode = iota
	modeLive
	modeVerbose
)

// progress shows a deploy or rollback as a short list of steps: redrawn in
// place on a terminal, one line per change anywhere else, and every line of
// output with --verbose.
type progress struct {
	out   io.Writer
	mode  progressMode
	color bool
	width int
	tick  time.Duration // spinner interval; 0 means no spinner
	// titleWidth is the columns a live row gives a title, for steps whose
	// titles are known to be longer than minTitleWidth.
	titleWidth int
	// gap sets the view off from what was printed above it by a blank line,
	// which the live view leaves anyway.
	gap bool
	now func() time.Time

	mu          sync.Mutex
	header      string
	notes       []string
	started     bool // header printed
	finished    bool
	began       time.Time
	steps       []*step
	partial     string
	partialStep string // the step key partial arrived under, if any
	sawStep     bool
	version     string
	drawn       int // lines of the live area on screen
	spin        int
	stop        chan struct{}
}

func newProgress(out io.Writer, verbose bool) *progress {
	p := &progress{out: out, now: time.Now, width: 80}
	switch {
	case verbose:
		p.mode = modeVerbose
	case isTerminal(out):
		p.mode = modeLive
		p.color = os.Getenv("NO_COLOR") == ""
		p.tick = 100 * time.Millisecond
		if w, _, err := term.GetSize(int(out.(*os.File).Fd())); err == nil && w > 0 {
			p.width = w
		}
	}
	p.began = p.now()
	return p
}

func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) && os.Getenv("TERM") != "dumb"
}

// Header sets the line shown above the steps, printed with the first of them.
func (p *progress) Header(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.header = fmt.Sprintf(format, args...)
}

// Note adds a line under the header.
func (p *progress) Note(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.notes = append(p.notes, fmt.Sprintf(format, args...))
}

// Begin starts one of the CLI's own steps.
func (p *progress) Begin(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.begin(key)
}

// Done ends a running step, with what it produced (a size, a count).
func (p *progress) Done(key, detail string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s := p.find(key); s != nil && s.state == stepRunning {
		p.finish(s, stepDone, detail)
	}
}

// Event takes one event of the API's stream.
func (p *progress) Event(ev portal.ReleaseEvent) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch ev.Type {
	case "output":
		if p.mode == modeVerbose {
			_, err := io.WriteString(p.out, ev.Data)
			return err
		}
		p.output(ev.Step, ev.Data)
	case "step":
		if p.mode == modeVerbose {
			return nil
		}
		p.sawStep = true
		switch ev.State {
		case "start":
			p.begin(ev.Step)
		case "progress":
			if s := p.find(ev.Step); s != nil && s.state == stepRunning {
				s.detail = ev.Detail
				p.redraw()
			}
		case "done":
			if v, ok := strings.CutPrefix(ev.Detail, "image "); ok && ev.Step == "build" {
				p.version = v
			}
			if s := p.find(ev.Step); s != nil && s.state == stepRunning {
				p.finish(s, stepDone, ev.Detail)
			}
		}
	}
	return nil
}

// Finish closes the view. On success every step still open is done — a
// rollback's stream does not say the route ended. On failure the running step
// is marked failed and its whole output printed, since that is where the
// reason is. Calling it again does nothing.
func (p *progress) Finish(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.finished {
		return
	}
	p.finished = true
	p.stopSpinner()
	if p.partial != "" {
		p.output("", "\n")
	}
	if !p.started {
		return
	}
	p.printHeader()
	cur := p.active()
	// A dropped connection is not a failure: the release carries on over
	// there, so its step is left as it was drawn, running.
	if errors.Is(err, portal.ErrStreamCut) {
		p.drawn = 0
		return
	}
	if err == nil {
		for _, s := range p.steps {
			if s.state == stepRunning {
				p.finish(s, stepDone, s.detail)
			}
		}
		return
	}
	if cur != nil {
		p.finish(cur, stepFailed, "")
	}
	if p.mode == modeVerbose {
		return
	}
	switch {
	case !p.sawStep:
		// Whatever the API said is already on screen.
	case cur != nil:
		p.dump(cur.lines, "    ")
	case len(p.steps) > 0:
		last := p.steps[len(p.steps)-1]
		p.failedAfter(last)
		p.dump(last.lines, "    ")
	}
}

// failedAfter reports a failure the API's stream never attributed to a
// running step: every step it named ended cleanly, so the last one to run is
// where the reason is.
func (p *progress) failedAfter(s *step) {
	mark := "✗"
	if p.mode == modeLive {
		p.clearLive()
		mark = p.paint("31", mark)
	}
	fmt.Fprintf(p.out, "%s Failed after %s\n", mark, s.title())
}

// Billing says when billing starts for the app the release went to, above the
// summary so the address stays the last line. An empty note says nothing.
func (p *progress) Billing(note string) {
	if note == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mode == modeLive {
		fmt.Fprintf(p.out, "\n  %s\n", note)
		return
	}
	fmt.Fprintln(p.out, note)
}

// Summary ends a successful release on the address it is served at.
func (p *progress) Summary(url string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	switch p.mode {
	case modeLive:
		meta := fmtDuration(p.now().Sub(p.began))
		if p.version != "" {
			meta = p.version + " · " + meta
		}
		fmt.Fprintf(p.out, "\n  → %s   %s\n", url, p.paint("2", meta))
	case modeVerbose:
		fmt.Fprintf(p.out, "\n✓ %s\n", url)
	default:
		fmt.Fprintln(p.out, url)
	}
}

func (p *progress) begin(key string) {
	// An API may start a step again (a release, once per process): it is the
	// same step, still running.
	if s := p.find(key); s != nil && s.state == stepRunning {
		return
	}
	if p.partial != "" {
		p.route(p.partialStep, strings.TrimRight(p.partial, "\r"))
		p.partial, p.partialStep = "", ""
	}
	p.printHeader()
	if cur := p.active(); cur != nil {
		p.finish(cur, stepDone, cur.detail)
	}
	s := &step{key: key, start: p.now()}
	p.steps = append(p.steps, s)
	if p.mode == modeLive {
		p.startSpinner()
		p.redraw()
		return
	}
	fmt.Fprintf(p.out, "→ %s\n", s.title())
}

func (p *progress) finish(s *step, state stepState, detail string) {
	s.state, s.end = state, p.now()
	if detail != "" {
		s.detail = detail
	}
	if p.mode == modeLive {
		p.clearLive()
		fmt.Fprintln(p.out, p.liveRow(s))
		p.redraw()
		return
	}
	fmt.Fprintln(p.out, plainRow(s))
}

// output files the lines of data under the step the API tagged them with.
func (p *progress) output(stepKey, data string) {
	lines := strings.Split(p.partial+data, "\n")
	p.partial = lines[len(lines)-1]
	if p.partial != "" {
		p.partialStep = stepKey
	} else {
		p.partialStep = ""
	}
	for _, l := range lines[:len(lines)-1] {
		p.route(stepKey, strings.TrimRight(l, "\r"))
	}
	p.redraw()
}

// route files one complete line under the step key names, or the running step
// if the caller left it blank. Until the API has named a step it may be one
// that names none, so its output is printed as it comes rather than held
// until the end.
func (p *progress) route(stepKey, line string) {
	switch s := p.find(stepKey); {
	case stepKey != "" && s != nil:
		s.add(line)
	case len(p.steps) > 0 && p.sawStep:
		p.steps[len(p.steps)-1].add(line)
	default:
		p.printHeader()
		p.clearLive()
		fmt.Fprintln(p.out, line) //nolint:errcheck
	}
}

func (p *progress) printHeader() {
	if p.started {
		return
	}
	p.started = true
	if p.header != "" {
		fmt.Fprintln(p.out, p.header)
	}
	for _, n := range p.notes {
		if p.mode == modeLive {
			fmt.Fprintln(p.out, p.paint("2", n))
		} else {
			fmt.Fprintln(p.out, n)
		}
	}
	if p.mode == modeLive || p.gap {
		fmt.Fprintln(p.out)
	}
}

// dump prints lines between blank lines, without the ones at either end.
func (p *progress) dump(lines []string, indent string) {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return
	}
	if indent != "" {
		fmt.Fprintln(p.out)
	}
	for _, l := range lines {
		fmt.Fprintln(p.out, indent+l)
	}
	if indent != "" {
		fmt.Fprintln(p.out)
	}
}

func (p *progress) find(key string) *step {
	for _, s := range slices.Backward(p.steps) {
		if s.key == key {
			return s
		}
	}
	return nil
}

func (p *progress) active() *step {
	if n := len(p.steps); n > 0 && p.steps[n-1].state == stepRunning {
		return p.steps[n-1]
	}
	return nil
}

func plainRow(s *step) string {
	mark := "✓"
	if s.state == stepFailed {
		mark = "✗"
	}
	row := mark + " " + s.title()
	if s.detail != "" {
		row += " " + s.detail
	}
	return row + " (" + fmtDuration(s.end.Sub(s.start)) + ")"
}

func fmtDuration(d time.Duration) string {
	switch {
	case d < 10*time.Second:
		return fmt.Sprintf("%.1fs", d.Seconds())
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	default:
		return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
}

func (p *progress) paint(code, s string) string {
	if !p.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// frame is the live area: the running step and the last lines of its output.
func (p *progress) frame() []string {
	s := p.active()
	if s == nil {
		return nil
	}
	lines := []string{truncate(p.liveRow(s), p.width-1)}
	for _, l := range tail(s.lines, tailLines) {
		lines = append(lines, p.paint("2", truncate("      │ "+printable(l), p.width-1)))
	}
	return lines
}

// redraw replaces the live area on screen with the current frame.
func (p *progress) redraw() {
	if p.mode != modeLive {
		return
	}
	p.clearLive()
	f := p.frame()
	for _, l := range f {
		fmt.Fprintln(p.out, l)
	}
	p.drawn = len(f)
}

func (p *progress) clearLive() {
	if p.mode != modeLive || p.drawn == 0 {
		return
	}
	// Up to the first line of the live area, then clear to the end of the screen.
	fmt.Fprintf(p.out, "\x1b[%dF\x1b[J", p.drawn)
	p.drawn = 0
}

func (p *progress) liveRow(s *step) string {
	mark := p.paint("32", "✓")
	switch s.state {
	case stepRunning:
		mark = spinnerFrames[p.spin%len(spinnerFrames)]
	case stepFailed:
		mark = p.paint("31", "✗")
	}
	end := s.end
	if s.state == stepRunning {
		end = p.now()
	}
	width := max(minTitleWidth, p.titleWidth)
	for _, st := range p.steps {
		width = max(width, utf8.RuneCountInString(st.title()))
	}
	row := fmt.Sprintf("  %s %-*s %-28s %6s", mark, width, s.title(), truncate(s.detail, 28), fmtDuration(end.Sub(s.start)))
	return strings.TrimRight(row, " ")
}

func (p *progress) startSpinner() {
	if p.tick == 0 || p.stop != nil {
		return
	}
	p.stop = make(chan struct{})
	go func(stop chan struct{}) {
		t := time.NewTicker(p.tick)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				p.mu.Lock()
				p.spin++
				p.redraw()
				p.mu.Unlock()
			}
		}
	}(p.stop)
}

func (p *progress) stopSpinner() {
	if p.stop != nil {
		close(p.stop)
		p.stop = nil
	}
}

// tail is the last n non-blank lines.
func tail(lines []string, n int) []string {
	var out []string
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			out = append([]string{lines[i]}, out...)
		}
	}
	return out
}

var escapeSeq = regexp.MustCompile(`\x1b(\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|.)`)

// printable is a line of output as one row of the live area can hold it: no
// escapes of its own, no control characters (bidirectional ones included),
// tabs as spaces. Of a line that redraws itself with \r, what the terminal
// would end up showing is kept.
func printable(s string) string {
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	s = escapeSeq.ReplaceAllString(s, "")
	var b strings.Builder
	col := 0
	for _, r := range s {
		switch {
		case r == '\t':
			n := 8 - col%8
			b.WriteString(strings.Repeat(" ", n))
			col += n
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0), bidiControl(r):
		default:
			b.WriteRune(r)
			col++
		}
	}
	return b.String()
}

// bidiControl says r reorders the text around it on screen, which could make
// a line read as something it is not.
func bidiControl(r rune) bool {
	return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0x200e || r == 0x200f || r == 0x061c
}

// printableText is printable for a text of several lines, a server's output
// for one: each line cleaned, the line breaks kept.
func printableText(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\r\n"), "\n")
	for i, l := range lines {
		lines[i] = printable(strings.TrimSuffix(l, "\r"))
	}
	return strings.Join(lines, "\n")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if n < 2 || len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
