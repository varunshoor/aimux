package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/varunshoor/aimux/internal/termtext"
)

const (
	heading        = "heading"
	focusedHeading = "focusedHeading"
	keyHints       = "keyHints"
	selected       = "selected"
	warning        = "warning"
	strongWarning  = "strongWarning"
	failure        = "failure"
	strongFailure  = "strongFailure"
	accent         = "accent"
	activity       = "activity"
	strongActivity = "strongActivity"
	success        = "success"
	strongSuccess  = "strongSuccess"
	unreadStyle    = "unread"
)

var basicColours = map[string]int{"black": 0, "red": 1, "green": 2, "yellow": 3, "blue": 4, "magenta": 5, "cyan": 6, "white": 7, "default": 9}

func colourCode(name string, background bool) string {
	base := 30
	if background {
		base = 40
	}
	if strings.HasPrefix(name, "#") {
		rgb, _ := strconv.ParseUint(name[1:], 16, 24)
		return fmt.Sprintf("%d;2;%d;%d;%d", base+8, rgb>>16, (rgb>>8)&255, rgb&255)
	}
	return strconv.Itoa(base + basicColours[name])
}

// tmux reports pane backgrounds as RGB, indexed colours or names. Use a
// readable light grey pair when the terminal's default palette is unknown.
func darkPane(bg string) bool {
	var c ansi.Color
	switch {
	case strings.HasPrefix(bg, "#"):
		n, err := strconv.ParseUint(bg[1:], 16, 24)
		if err != nil {
			return false
		}
		c = ansi.RGBColor{R: uint8(n >> 16), G: uint8(n >> 8), B: uint8(n)}
	case strings.HasPrefix(bg, "colour"):
		n, err := strconv.ParseUint(strings.TrimPrefix(bg, "colour"), 10, 8)
		if err != nil {
			return false
		}
		c = ansi.IndexedColor(n)
	default:
		return bg == "dark" || bg == "black" || bg == "brightblack"
	}
	r, g, b, _ := c.RGBA()
	return 299*r+587*g+114*b < 1000*0x8000
}

func inactiveSelection(line string, width int, bg string) string {
	style := "48;5;251;38;5;236"
	if darkPane(bg) {
		style = "48;5;238;38;5;253"
	}
	// The tree resets its colours after each status, branch and indent.
	// Restore the row background there too, right through the padding.
	line = strings.ReplaceAll(fitLine(line, width), "\033[0", "\033[0;"+style)
	line = strings.ReplaceAll(line, "\033[39m", "\033["+style+"m")
	return "\033[" + style + "m" + line + "\033[0m"
}

func (a appearance) code(style string) string {
	t := a.settings().Theme
	switch style {
	case heading:
		return "1;" + colourCode(t.Accent, false)
	case focusedHeading:
		return "1;7;" + colourCode(t.Accent, false)
	case keyHints:
		return "1;" + colourCode(t.Shortcut, false)
	case selected:
		if t.Selection == "underline" {
			return "1;4"
		}
		return "1;7"
	case strongWarning:
		return "1;" + colourCode(t.Warning, false)
	case warning:
		return colourCode(t.Warning, false)
	case strongFailure:
		return "1;" + colourCode(t.Error, false)
	case failure:
		return colourCode(t.Error, false)
	case activity:
		return colourCode(t.Activity, false)
	case strongActivity:
		return "1;" + colourCode(t.Activity, false)
	case accent:
		return colourCode(t.Accent, false)
	case success:
		return colourCode(t.Success, false)
	case strongSuccess:
		return "1;" + colourCode(t.Success, false)
	case unreadStyle:
		return colourCode(t.Unread, false)
	default:
		return style
	}
}

// Reverse video swaps foreground and background on selected rows.
func (a appearance) colorMarker(line, glyph, style, colour string) string {
	t := a.settings().Theme
	bg := style == selected && t.Selection == "reverse"
	end := "39"
	if bg {
		end = "49"
	} else if style == heading {
		end = colourCode(t.Accent, false)
	}
	return strings.Replace(line, glyph, "\033["+colourCode(colour, bg)+"m"+glyph+"\033["+end+"m", 1)
}

func (a appearance) styledLine(style, content string, width int) string {
	line := ansi.Truncate(" "+termtext.Clean(content), width, a.symbols("…"))
	if style == keyHints {
		// Only UI-authored shortcut lists opt in. Preserve the spacing and
		// truncate before inserting colour so even a clipped hint resets.
		key := "\033[" + a.code(keyHints) + "m"
		words := strings.Split(line, " ")
		for i, word := range words {
			if isShortcut(word) {
				words[i] = key + word + "\033[0m"
			}
		}
		return strings.Join(words, " ")
	}
	if style == selected || style == focusedHeading {
		line += strings.Repeat(" ", max(0, width-ansi.StringWidth(line)))
	}
	return "\033[" + a.code(style) + "m" + line + "\033[0m"
}

// Highlight one field without tinting names, paths or result text. A focused
// row keeps the terminal's selection contrast across the entire line.
func (a appearance) fieldLine(focused bool, style, before, field, after string, width int) string {
	if focused {
		return a.styledLine(selected, before+field+after, width)
	}
	line := " " + termtext.Clean(before) + "\033[" + a.code(style) + "m" + termtext.Clean(field) + "\033[0m" + termtext.Clean(after)
	return ansi.Truncate(line, width, a.symbols("…"))
}

func isShortcut(word string) bool {
	switch word {
	case "Enter", "Alt+Enter", "Esc", "Tab", "Space", "PgUp", "PgDn", "PgUp/PgDn", "j/k",
		"↑↓", "↑", "↓", "→", "←", "↵", "−", "^v", "^", ">", "<", "-", "+", "[", "]", "/", "?":
		return true
	}
	if len(word) == 1 {
		return word[0] >= 'a' && word[0] <= 'z' || word[0] >= 'A' && word[0] <= 'Z'
	}
	if strings.HasPrefix(word, "F") {
		_, err := strconv.Atoi(word[1:])
		return err == nil
	}
	return strings.HasPrefix(word, "Ctrl+")
}

// Focus always takes priority over saved or enabled choices.
func optionStyle(focused, enabled bool) string {
	if focused {
		return selected
	}
	if enabled {
		return success
	}
	return "0"
}

func jobStyle(state string) string {
	switch state {
	case "running":
		return activity
	case "completed":
		return success
	case "failed":
		return failure
	case "stopped", "cancelled":
		return warning
	default:
		return "0"
	}
}

var icons = map[string]string{
	"Completed": "✓",
	"claude":    "C", "codex": "D", "opencode": "O", "agy": "A", "grok": "G",
	"worktree": "⎇",
	"Working":  "◐", "Active": "◆", "Idle": "○", "Starting": "…", "Input": "?", "Error": "!",
}

var asciiIcons = map[string]string{
	"Completed": "v",
	"worktree":  "W",
	"Working":   "~", "Active": "+", "Idle": "o", "Starting": ".", "Input": "?", "Error": "!",
}

var nerdIcons = map[string]string{
	"Completed": "\uf00c",
	"claude":    "\uf069", "codex": "\uf121", "opencode": "\uf120", "agy": "\uf135", "grok": "\uf005",
	"worktree": "\uf126",
	"Working":  "\uf110", "Active": "\uf0e7", "Idle": "\uf10c", "Starting": "\uf1ce", "Input": "\uf059", "Error": "\uf071",
}

func (a appearance) icon(id string) string {
	switch a.settings().General.Icons {
	case "nerd":
		if s := nerdIcons[id]; s != "" {
			return s
		}
	case "ascii":
		if s := asciiIcons[id]; s != "" {
			return s
		}
	}
	if s := icons[id]; s != "" {
		return s
	}
	return ">"
}

// Translate only AIMux chrome. Never transliterate paths, reviewed text or diffs.
var asciiSymbols = strings.NewReplacer(
	"·", "-", "–", "-", "…", "~", "‹", "<", "›", ">", "←", "<", "↑", "^", "→", ">", "↓", "v", "↵", "Enter", "−", "-",
	"─", "-", "│", "|", "└", "\\", "├", "+", "▏", "|", "▶", ">", "▸", ">", "▾", "v", "○", "o", "●", "*", "⚡", "#", "✓", "x",
)

func (a appearance) symbols(s string) string {
	if a.settings().General.Icons == "ascii" {
		return asciiSymbols.Replace(s)
	}
	return s
}
