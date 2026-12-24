package delegate

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestStream(t *testing.T) {
	for _, tc := range []struct{ name, events, tool string }{
		{"codex", `{"type":"item.started","item":{"type":"command_execution","command":"/bin/zsh -lc 'git status --secret'"}}
{"type":"item.completed","item":{"type":"file_change","changes":[{"path":"test.go"}]}}
{"type":"item.completed","item":{"type":"reasoning","text":"secret"}}
{"type":"item.completed","item":{"type":"agent_message","text":"answer"}}
{"type":"turn.completed"}`, "Edit test.go,Run git"},
		{"claude", `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"secret"},{"type":"tool_use","name":"Read","input":{"file_path":"a.go"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"secret"}]}}
{"type":"result","result":"answer"}`, "Read a.go"},
		{"opencode", `{"type":"tool_use","part":{"tool":"write","state":{"input":{"filePath":"a.go","content":"secret"},"output":"secret"}}}
{"type":"text","part":{"text":"answer"}}`, "write a.go"},
		{"agy", `{"type":"tool_use","tool_name":"Read","parameters":{"path":"a.go"}}
{"type":"message","role":"user","content":"secret"}
{"type":"message","role":"assistant","content":"ans"}
{"type":"message","role":"assistant","content":"wer"}`, "Read a.go"},
		{"plain", "answer", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s workerStream
			for _, b := range []byte(tc.events) {
				_, _ = s.Write([]byte{b})
			}
			if got := s.result(); got != "answer" || strings.Join(s.recent, ",") != tc.tool || s.failed {
				t.Fatal(got, s.recent)
			}
		})
	}
}

func TestStreamBounds(t *testing.T) {
	var s workerStream
	_, _ = s.Write([]byte("{" + strings.Repeat("a", 3<<20) + "}\n"))
	_, _ = s.Write([]byte(`{"type":"result","is_error":true,"result":"failed"}`))
	if got := s.result(); !s.failed || got != "failed" {
		t.Fatal(got)
	}
}

func TestLongReview(t *testing.T) {
	review := "First finding\n\n" + strings.Repeat("Verify → test & check\n", 1500) + "Last finding"
	envelope, err := json.Marshal(map[string]any{"event": "result", "result": map[string]any{
		"response": review, "status": "SUCCESS", "usage": map[string]int{"total_tokens": 1000},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var s workerStream
	_, _ = s.Write(envelope)
	if status, result := s.outcome(context.Background(), nil, nil, true); status != "completed" || result != review {
		t.Fatalf("review changed during parsing (%s, %d bytes)", status, len(result))
	}
	var oversized workerStream
	_, _ = oversized.Write([]byte(`{"type":"text","part":{"text":"` + strings.Repeat("x", answerLimit) + `"}}` + "\n"))
	_, _ = oversized.Write([]byte(`{"type":"text","part":{"text":"extra"}}`))
	if status, result := oversized.outcome(context.Background(), nil, nil, true); status != "failed" || !strings.Contains(result, "1 MiB") {
		t.Fatal("partial review could be sent as a complete result")
	}
}

func TestWorkerFailures(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "dummy-secret")
	exit := errors.New("exit status 1")
	for _, tc := range []struct {
		name, events string
		exit         error
		want         string
	}{
		{"claude result", `{"type":"result","is_error":true,"result":"HTTP 401 Invalid API key dummy-secret"}`, exit, "HTTP 401 Invalid API key [redacted]"},
		{"claude assistant", `{"type":"assistant","error":"authentication_failed","message":{"content":[{"type":"text","text":"Invalid API key"},{"type":"thinking","thinking":"secret"}]}}
{"type":"result","is_error":true}`, exit, "Invalid API key"},
		{"claude errors", `{"type":"result","is_error":true,"errors":["Denied","Check login"]}`, nil, "Denied\nCheck login"},
		{"agy error", `{"event":"result","result":{"status":"ERROR","error":"Unknown model","response":""}}`, exit, "Unknown model"},
		{"codex failure", `{"type":"turn.failed","error":{"message":"Access denied"}}`, exit, "Access denied"},
		{"partial answer", `{"type":"assistant","message":{"content":[{"type":"text","text":"incomplete answer"}]}}`, exit, "exit status 1\nwarning"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var s workerStream
			_, _ = s.Write([]byte(tc.events))
			status, got := s.outcome(context.Background(), tc.exit, outputTail("warning"), true)
			if status != "failed" || got != tc.want {
				t.Fatalf("%s %q", status, got)
			}
		})
	}
}

func TestAgyStream(t *testing.T) {
	var s workerStream
	events := `{"event":"init","init":{"tools":["run_command"]}}
{"event":"step_update","step_update":{"step_type":"user_input","text_delta":"private"}}
{"event":"step_update","step_update":{"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"parameters":{"CommandLine":"git status --secret"},"output":"private"}}}
{"event":"step_update","step_update":{"step_type":"tool","tool_info":{"name":"view_file","parameters":{"AbsolutePath":"app.go"}}}}
{"event":"step_update","step_update":{"step_type":"agent_response","state":"ACTIVE","text_delta":"partial"}}
{"event":"step_update","step_update":{"step_type":"agent_response","state":"DONE","text_delta":"answer"}}
{"event":"result","result":{"status":"SUCCESS","response":"Final response","usage":{}}}`
	for _, b := range []byte(events) {
		_, _ = s.Write([]byte{b})
	}
	status, got := s.outcome(context.Background(), nil, nil, true)
	if status != "completed" || got != "Final response" || strings.Join(s.recent, ",") != "Writing response,view_file app.go,Run git,agy ready" {
		t.Fatal(status, got, s.recent)
	}
}
