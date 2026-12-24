package ui

import (
	"fmt"
	"strings"

	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Dialogs reserve their shortcuts before sizing lists and editors. Only
// explicit hints go in the footer, so inline help and key lists can scroll.
type dialogLayout struct {
	appearance
	width, rows int
	body, hints []string
	warning     string
}

func (d *dialogLayout) add(style, text string) {
	d.body = append(d.body, d.styledLine(style, text, d.width))
}

func (d *dialogLayout) hint(text string) {
	d.fitHint(text, "")
}

// Keep each set of actions on one row, even when a short label is needed.
// A change in width shouldn't move the editor or change the page size.
func (d *dialogLayout) fitHint(text, short string) {
	text = d.symbols(text)
	if ansi.StringWidth(text) >= d.width {
		text = strings.Join(strings.Fields(text), " ")
		if short != "" && ansi.StringWidth(text) >= d.width {
			text = d.symbols(short)
		}
	}
	d.hints = append(d.hints, d.styledLine(keyHints, text, d.width))
}

// Keep the consequence of submitting a preview prominent.
func (d *dialogLayout) action(text string) {
	d.hints = append(d.hints, d.styledLine(strongWarning, d.symbols(text), d.width))
}

func (d *dialogLayout) room() int {
	space := d.rows - len(d.body)
	if len(d.hints) > 0 {
		space -= 1 + len(d.hints) // divider or validation message, then shortcuts
	}
	return max(0, space)
}

func (d *dialogLayout) view() string {
	if len(d.hints) == 0 {
		return strings.Join(d.body[:min(len(d.body), d.rows)], "\n")
	}
	lines := make([]string, d.rows)
	copy(lines, d.body)
	start := max(0, d.rows-len(d.hints))
	copy(lines[start:], d.hints)
	// On very short terminals give up the rule before clipping content.
	if start > 0 {
		if d.warning != "" {
			lines[start-1] = d.styledLine(strongWarning, d.warning, d.width)
		} else if len(d.body) < start {
			lines[start-1] = d.styledLine("2", strings.Repeat(d.symbols("─"), max(0, d.width-1)), d.width)
		}
	}
	return strings.Join(lines, "\n")
}

// dialogFrame paints an overlay inside a normal pane. Only the inner size
// reaches the editor so wrapping, cursor motion and paging use the same box.
type dialogFrame struct {
	tea.Model
	appearance
	kind                                          string
	backdrop                                      []string
	width, height, left, top, boxWidth, boxHeight int
}

func (f *dialogFrame) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		msg = f.resize(size)
	}
	var cmd tea.Cmd
	f.Model, cmd = f.Model.Update(msg)
	return f, cmd
}

func (f *dialogFrame) resize(size tea.WindowSizeMsg) tea.WindowSizeMsg {
	f.width, f.height = size.Width, size.Height
	f.boxWidth, f.boxHeight = 0, 0
	if f.width < 44 || f.height < 12 {
		return size
	}
	w, h := min(116, max(64, f.width*85/100)), min(38, max(20, f.height*85/100))
	switch f.kind {
	case "models":
		w, h = 66, 20
	case "quit":
		w, h = 58, 9
	case "inbox":
		w, h = min(w, 90), min(h, 26)
	}
	f.boxWidth, f.boxHeight = min(f.width-2, w), min(f.height, h)
	f.left, f.top = (f.width-f.boxWidth)/2, (f.height-f.boxHeight)/2
	return tea.WindowSizeMsg{Width: f.boxWidth - 2, Height: f.boxHeight - 2}
}

func fitLine(s string, width int) string {
	s = ansi.Truncate(s, width, "")
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

func (f *dialogFrame) View() string {
	content := f.Model.View()
	if f.boxWidth == 0 {
		return content
	}
	tl, tr, bl, br, h, v := "╭", "╮", "╰", "╯", "─", "│"
	if f.settings().General.Icons == "ascii" {
		tl, tr, bl, br, h, v = "+", "+", "+", "+", "-", "|"
	}
	border := "\033[" + f.code(heading) + "m"
	const reset = "\033[0m"
	const dim = "\033[2m"
	label := " " + f.kind + " "
	inner := f.boxWidth - 2
	top := border + tl + h + label + strings.Repeat(h, inner-1-ansi.StringWidth(label)) + tr + reset
	bottom := border + bl + strings.Repeat(h, inner) + br + reset
	edge := border + v + reset
	lines := strings.Split(content, "\n")
	out := make([]string, f.height)
	for y := range out {
		bg := ""
		if y < len(f.backdrop) {
			bg = f.backdrop[y]
		}
		row := y - f.top
		var body string
		switch {
		case row < 0 || row >= f.boxHeight:
			out[y] = dim + ansi.Truncate(bg, f.width-1, "") + reset
			continue
		case row == 0:
			body = top
		case row == f.boxHeight-1:
			body = bottom
		default:
			line := ""
			if row-1 < len(lines) {
				line = lines[row-1]
			}
			body = edge + fitLine(line, inner) + reset + edge
		}
		left := fitLine(bg, f.left)
		right := ansi.Cut(bg, f.left+f.boxWidth, f.width-1)
		out[y] = dim + left + reset + body + dim + right + reset
	}
	return strings.Join(out, "\n")
}

// Snapshot only visible project content before zooming. The sidebar has
// already released its terminal to the child, so render its rows locally.
// Never replay control sequences from the agent or save the capture to disk.
func (m *model) backdrop(before paneView) []string {
	info, err := tmux.Output("display-message", "-pt", m.Sidebar, "#{pane_width} #{pane_height}")
	var cols, rows int
	if err != nil {
		return nil
	}
	if _, err = fmt.Sscan(info, &cols, &rows); err != nil || cols < 1 || rows < 1 {
		return nil
	}
	var preview []string
	if m.Active != "" && (!before.zoomed || before.focus == m.Active) {
		if screen, e := tmux.Output("capture-pane", "-pt", m.Active); e == nil {
			preview = strings.Split(ansi.Strip(screen), "\n")
			for i, s := range preview {
				preview[i] = termtext.Clean(s)
			}
		}
	}
	if before.zoomed && before.focus != m.Sidebar {
		return preview
	}
	side := *m
	side.modal, side.cols, side.rows = false, cols, rows
	bg := strings.Split(ansi.Strip(side.View()), "\n")
	if len(preview) == 0 {
		return bg
	}
	for len(bg) < rows {
		bg = append(bg, "")
	}
	for i := range bg {
		bg[i] = fitLine(bg[i], cols) + m.symbols("│")
		if i < len(preview) {
			bg[i] += preview[i]
		}
	}
	return bg
}
