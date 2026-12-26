package delegate

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
)

// Keep a short history outside the final answer. Only tool names and file
// paths go here, never tool output, arguments, or reasoning blocks.
type workerStream struct {
	pane                          string
	conversationID                string
	line                          []byte
	oversized, structured, failed bool
	answer, plain                 answerBuffer
	failure                       outputTail
	recent                        []string
	updates                       chan string
}

// Keep the beginning of long reviews. An over-limit answer must never be
// silently forwarded to another agent as though it were complete.
const answerLimit = 1 << 20

type answerBuffer []byte

func (b *answerBuffer) append(p []byte) {
	*b = append(*b, p[:min(len(p), answerLimit+1-len(*b))]...)
}

func (s *workerStream) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		part, rest, done := bytes.Cut(p, []byte{'\n'})
		if len(s.line)+len(part) > 2<<20 {
			s.oversized = true
		}
		if !s.oversized {
			s.line = append(s.line, part...)
		}
		if done {
			s.flush()
		}
		p = rest
	}
	return n, nil
}

func (s *workerStream) flush() {
	line := bytes.TrimSpace(s.line)
	defer func() { s.line = s.line[:0]; s.oversized = false }()
	if s.oversized {
		return
	}
	if len(line) > 0 && line[0] == '{' {
		var e streamEvent
		if json.Unmarshal(line, &e) == nil && (e.Type != "" || e.Event != "") {
			s.structured = true
			s.event(e)
			return
		}
		if s.structured || !json.Valid(line) {
			return
		}
	}
	if !s.structured {
		if len(s.plain) > 0 {
			s.plain.append([]byte{'\n'})
		}
		s.plain.append(s.line)
	}
}

func (s *workerStream) result() string {
	if len(s.line) > 0 {
		s.flush()
	}
	answer := s.answer
	if !s.structured {
		answer = s.plain
	}
	if len(answer) > answerLimit {
		s.fail("Worker response exceeded 1 MiB. Request a shorter response.")
		return ""
	}
	return termtext.Message(string(answer))
}

func (s *workerStream) report(action string) {
	action = termtext.Title(action)
	if action == "" || len(s.recent) > 0 && s.recent[0] == action {
		return
	}
	s.recent = append([]string{action}, s.recent[:min(len(s.recent), 5)]...)
	if s.pane == "" {
		return
	}
	fmt.Print("\r\033[K  · " + action + "\n")
	if s.updates != nil {
		select {
		case <-s.updates:
		default:
		}
		s.updates <- strings.Join(s.recent, "\n")
	}
}

// Coalesce bursts without delaying the provider's stdout reader. Join the
// publisher before clearing the pane option so old turns cannot leak through.
func (s *workerStream) startProgress() func() {
	updates := make(chan string, 1)
	s.updates = updates
	done := make(chan struct{})
	go func() {
		defer close(done)
		start := time.Now()
		last := start
		tick := time.NewTicker(300 * time.Millisecond)
		defer tick.Stop()
		for now := range tick.C {
			select {
			case value, ok := <-updates:
				if !ok {
					return
				}
				last = now
				data := base64.RawURLEncoding.EncodeToString([]byte(value))
				_ = tmux.Run("set-option", "-pt", s.pane, "@aimux_progress", data)
			default:
				// A quiet stream only tells us that the process hasn't exited.
				if now.Sub(last) >= 15*time.Second {
					fmt.Printf("\r\033[K  · %s elapsed since launch", now.Sub(start).Truncate(time.Second))
					last = now
				}
			}
		}
	}()
	return func() { close(updates); <-done }
}

// DecodeProgress reads activity stored in a tmux pane option.
func DecodeProgress(encoded string) string {
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return ""
	}
	return termtext.Message(string(data))
}

// FirstActivity extracts one line for the compact sidebar.
func FirstActivity(activity string) string {
	line, _, _ := strings.Cut(activity, "\n")
	if line == "" {
		return "Working…"
	}
	return line
}

type toolInput struct {
	FilePath      string `json:"file_path"`
	File          string `json:"filePath"`
	Path, Command string
}

type streamPart struct {
	Type, Name, Text, Tool, Command string
	Input                           toolInput
	State                           struct{ Input toolInput }
	Changes                         []struct{ Path, Kind string }
}

type streamEvent struct {
	Type, Role, Event     string
	ConversationID        string `json:"conversation_id"`
	Result, Error, Errors json.RawMessage
	Step                  agyStep `json:"step_update"`
	Tool                  string  `json:"tool_name"`
	Parameters            toolInput
	IsError               bool `json:"is_error"`
	Message               json.RawMessage
	Content               json.RawMessage
	Part, Item            streamPart
}

type agyStep struct {
	Type string `json:"step_type"`
	Tool string `json:"tool_name"`
	Info struct {
		Name       string
		Parameters struct {
			CommandLine, AbsolutePath, TargetFile string
		}
	} `json:"tool_info"`
}

// agy wraps updates and the final answer in separate event envelopes.
// Do not publish text deltas, tool output or raw event JSON.
func (s *workerStream) agy(e streamEvent) {
	if e.ConversationID != "" {
		s.conversationID = e.ConversationID
	}
	switch e.Event {
	case "init":
		s.report("agy ready")
	case "step_update":
		step := e.Step
		switch step.Type {
		case "tool":
			p := step.Info.Parameters
			s.tool(firstNonempty(step.Tool, step.Info.Name, "Tool"), toolInput{Command: p.CommandLine, FilePath: p.AbsolutePath, Path: p.TargetFile})
		case "agent_response":
			s.report("Writing response")
		case "checkpoint":
			s.report("Saving checkpoint")
		}
	case "result":
		var r struct {
			ConversationID   string `json:"conversation_id"`
			Status, Response string
			Error            json.RawMessage
		}
		if json.Unmarshal(e.Result, &r) != nil {
			s.fail("Invalid agy result")
		} else {
			if r.ConversationID != "" {
				s.conversationID = r.ConversationID
			}
			if r.Status != "SUCCESS" {
				s.fail(firstNonempty(errorMessage(r.Error), r.Response, "agy failed"))
			} else {
				s.text(r.Response, true)
			}
		}
	}
}

func firstNonempty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func errorMessage(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var detail struct{ Message string }
	_ = json.Unmarshal(raw, &detail)
	return detail.Message
}

func (s *workerStream) fail(message string) {
	s.failed = true
	if strings.TrimSpace(message) != "" {
		s.failure = nil
		_, _ = s.failure.Write([]byte(message))
	}
}

var executableName = regexp.MustCompile(`^[a-zA-Z0-9._+-]{1,32}$`)

func commandName(command string) string {
	parts := strings.Fields(command)
	if len(parts) == 0 {
		return "shell"
	}
	name := filepath.Base(parts[0])
	if slices.Contains([]string{"sh", "zsh", "bash", "fish"}, name) && len(parts) > 2 && strings.HasPrefix(parts[1], "-") {
		name = filepath.Base(strings.Trim(parts[2], "'\""))
	}
	if !executableName.MatchString(name) {
		return "shell"
	}
	return name
}

func (s *workerStream) tool(name string, in toolInput) {
	switch {
	case in.Command != "":
		s.report("Run " + commandName(in.Command))
	case in.FilePath != "":
		s.report(name + " " + in.FilePath)
	case in.File != "":
		s.report(name + " " + in.File)
	case in.Path != "":
		s.report(name + " " + in.Path)
	default:
		s.report(name)
	}
}

func (s *workerStream) text(value string, replace bool) {
	if replace {
		s.answer = nil
	}
	if value != "" {
		s.answer.append([]byte(value))
	}
}

func (s *workerStream) event(e streamEvent) {
	if e.Event != "" && e.Type == "" {
		s.agy(e)
		return
	}
	switch e.Type {
	case "item.started", "item.updated", "item.completed":
		i := e.Item
		switch i.Type {
		case "command_execution":
			s.tool("Shell", toolInput{Command: i.Command})
		case "file_change":
			for _, c := range i.Changes {
				s.report("Edit " + c.Path)
			}
		case "mcp_tool_call", "dynamic_tool_call":
			s.report("Tool " + i.Tool)
		case "web_search":
			s.report("Search web")
		case "agent_message":
			if e.Type == "item.completed" {
				s.text(i.Text, true)
			}
		}
	case "assistant":
		var m struct{ Content []streamPart }
		if json.Unmarshal(e.Message, &m) != nil {
			return
		}
		var texts []string
		for _, p := range m.Content {
			switch p.Type {
			case "text":
				texts = append(texts, p.Text)
			case "tool_use":
				s.tool(p.Name, p.Input)
			}
		}
		if reason := errorMessage(e.Error); reason != "" {
			s.fail(firstNonempty(strings.Join(texts, "\n"), reason))
		} else if len(texts) > 0 {
			s.text(strings.Join(texts, "\n"), true)
		}
	case "tool_use":
		if e.Part.Tool != "" {
			s.tool(e.Part.Tool, e.Part.State.Input)
		} else {
			s.tool(e.Tool, e.Parameters)
		}
	case "text":
		s.text(e.Part.Text, false)
	case "message":
		var text string
		if e.Role == "assistant" && json.Unmarshal(e.Content, &text) == nil {
			s.text(text, false)
		}
	case "result":
		s.failed = e.IsError
		var result string
		_ = json.Unmarshal(e.Result, &result)
		if e.IsError {
			var messages []string
			_ = json.Unmarshal(e.Errors, &messages)
			s.fail(firstNonempty(result, strings.Join(messages, "\n"), errorMessage(e.Error)))
		}
		if result != "" {
			s.text(result, true)
		}
	case "turn.failed", "error":
		s.fail(firstNonempty(errorMessage(e.Error), errorMessage(e.Message)))
	case "turn.completed":
		s.failed = false
	}
}
