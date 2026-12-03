package ui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"golang.org/x/term"

	"github.com/Minesto23/Nook/internal/doctor"
	"github.com/Minesto23/Nook/internal/profile"
)

const (
	ansiReset  = "\033[0m"
	ansiBold   = "\033[1m"
	ansiDim    = "\033[2m"
	ansiRed    = "\033[31m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiCyan   = "\033[36m"
)

// Printer handles user-facing formatted output while respecting NO_COLOR and TTY state.
type Printer struct {
	Out   io.Writer
	Err   io.Writer
	Color bool
}

// NewPrinter constructs a Printer with automatic TTY and NO_COLOR detection.
func NewPrinter(out, errOut io.Writer) *Printer {
	color := os.Getenv("NO_COLOR") == "" && isTerminalWriter(out)
	return &Printer{
		Out:   out,
		Err:   errOut,
		Color: color,
	}
}

func isTerminalWriter(w io.Writer) bool {
	if f, ok := w.(*os.File); ok {
		return term.IsTerminal(int(f.Fd()))
	}
	return false
}

func (p *Printer) paint(code, s string) string {
	if !p.Color {
		return s
	}
	return code + s + ansiReset
}

func (p *Printer) Infof(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	_, _ = fmt.Fprintln(p.Err, p.paint(ansiCyan, "nook:")+" "+msg)
}

func (p *Printer) Warnf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	_, _ = fmt.Fprintln(p.Err, p.paint(ansiYellow, "warning:")+" "+msg)
}

func (p *Printer) Errorf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	_, _ = fmt.Fprintln(p.Err, p.paint(ansiRed, "error:")+" "+msg)
}

func (p *Printer) Successf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	_, _ = fmt.Fprintln(p.Err, p.paint(ansiGreen, "ok:")+" "+msg)
}

// PrintProfileTable renders the profile listing table with tabwriter.
// Shadowed profiles are marked with an asterisk (*).
func (p *Printer) PrintProfileTable(entries []profile.ListEntry) {
	var buf strings.Builder
	tw := tabwriter.NewWriter(&buf, 0, 4, 3, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tSOURCE\tIMAGE\tDESCRIPTION")
	hasShadowed := false
	for _, e := range entries {
		name := e.Name
		if e.Shadowed {
			name += "*"
			hasShadowed = true
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", name, e.Source, e.Image, e.Description)
	}
	_ = tw.Flush()

	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) > 0 {
		_, _ = fmt.Fprintln(p.Out, p.paint(ansiBold, lines[0]))
		for _, line := range lines[1:] {
			_, _ = fmt.Fprintln(p.Out, line)
		}
	}
	if hasShadowed {
		_, _ = fmt.Fprintln(p.Out, p.paint(ansiDim, "\n* shadows a profile of the same name from a lower-priority source"))
	}
}

// PrintDoctorReport formats diagnostic check results with actionable hints.
func (p *Printer) PrintDoctorReport(checks []doctor.Check) {
	for _, c := range checks {
		badge := p.paint(ansiGreen, "[PASS]")
		if !c.Passed {
			badge = p.paint(ansiRed, "[FAIL]")
		}
		_, _ = fmt.Fprintf(p.Out, "%s %s: %s\n", badge, c.Name, c.Detail)
		if !c.Passed && c.Hint != "" {
			_, _ = fmt.Fprintf(p.Out, "       %s %s\n", p.paint(ansiYellow, "hint:"), c.Hint)
		}
	}
}

// PromptYesNo asks a yes/no question and reads a single line from r.
func PromptYesNo(r io.Reader, w io.Writer, question string, defaultYes bool) bool {
	suffix := " [y/N]: "
	if defaultYes {
		suffix = " [Y/n]: "
	}
	_, _ = fmt.Fprint(w, question+suffix)
	scanner := bufio.NewScanner(r)
	if !scanner.Scan() {
		return defaultYes
	}
	ans := strings.TrimSpace(strings.ToLower(scanner.Text()))
	if ans == "" {
		return defaultYes
	}
	return ans == "y" || ans == "yes"
}

// PromptLine reads a single line of input with an optional default value.
func PromptLine(scanner *bufio.Scanner, w io.Writer, label, defaultVal string) string {
	if defaultVal != "" {
		_, _ = fmt.Fprintf(w, "%s [%s]: ", label, defaultVal)
	} else {
		_, _ = fmt.Fprintf(w, "%s: ", label)
	}
	if !scanner.Scan() {
		return defaultVal
	}
	ans := strings.TrimSpace(scanner.Text())
	if ans == "" {
		return defaultVal
	}
	return ans
}
