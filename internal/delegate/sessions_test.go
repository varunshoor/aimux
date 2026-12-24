package delegate

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/varunshoor/aimux/internal/agent"
)

func TestSessionExchange(t *testing.T) {
	now := time.Now()
	var box mailbox
	a, b, c := sessionPeer{ID: "a"}, sessionPeer{ID: "b"}, sessionPeer{ID: "c"}
	q, err := box.enqueue(a, sessionSend{To: b.ID, Message: "Which API?\r\n\x1b[201~v2?", RequestReply: true}, now)
	if err != nil || q.Status != queued || q.Message != "Which API?\nv2?" {
		t.Fatal(q, err)
	}
	if text := q.prompt(); !strings.Contains(text, "> Which API?\n> v2?") || !strings.Contains(text, `reply_to="`+q.ID+`"`) || strings.ContainsAny(text, "\x1b\r") {
		t.Fatal(text)
	}
	reply := sessionSend{To: a.ID, ReplyTo: q.ID, Message: "Yes"}
	if _, err := box.enqueue(b, reply, now); err == nil {
		t.Fatal("answered a question before receiving it")
	}
	if _, _, err := box.receive(c.ID, q.ID); err == nil {
		t.Fatal("unrelated session could wait for an answer")
	}
	if got, dirty, err := box.receive(a.ID, q.ID); err != nil || dirty || len(got.Messages) != 0 {
		t.Fatal(got, dirty, err)
	}
	got, dirty, err := box.receive(b.ID, "")
	if err != nil || !dirty || len(got.Messages) != 1 || got.Messages[0].Status != read {
		t.Fatal(got, dirty, err)
	}
	if _, err := box.enqueue(c, reply, now); err == nil {
		t.Fatal("another recipient could answer")
	}
	if _, err := box.enqueue(b, sessionSend{To: c.ID, ReplyTo: q.ID, Message: "relay"}, now); err == nil {
		t.Fatal("reply could be redirected")
	}
	if _, err := box.enqueue(b, sessionSend{To: a.ID, ReplyTo: q.ID, Message: "again?", RequestReply: true}, now); err == nil {
		t.Fatal("reply could start another exchange")
	}
	note, err := box.enqueue(c, sessionSend{To: a.ID, Message: "separate"}, now)
	if err != nil {
		t.Fatal(err)
	}
	r, err := box.enqueue(b, reply, now)
	if err != nil || !box.find(q.ID).Replied || strings.Contains(r.prompt(), "session_send") {
		t.Fatal(r, err)
	}
	if _, err := box.enqueue(b, reply, now); err == nil {
		t.Fatal("duplicate reply")
	}
	got, dirty, err = box.receive(a.ID, q.ID)
	if err != nil || !dirty || len(got.Messages) != 1 || got.Messages[0].ID != r.ID || box.find(note.ID).Status != queued {
		t.Fatal(got, dirty, err)
	}
	if _, err := box.enqueue(a, sessionSend{To: b.ID, ReplyTo: r.ID, Message: "again"}, now); err == nil {
		t.Fatal("replied to an answer")
	}
}

func TestSessionQueueIdentityAndOrder(t *testing.T) {
	agents := []agent.Agent{
		{Pane: "%1", PID: "10", Provider: "codex"},
		{Pane: "%2", PID: "20", Provider: "claude"},
		{Pane: "%3", PID: "30", Provider: "claude"},
	}
	var box mailbox
	for _, target := range []int{1, 1, 2} {
		if _, err := box.enqueue(sessionPeer{ID: peerID(agents[0])}, sessionSend{To: peerID(agents[target]), Message: "note"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	got := box.pending(agents)
	if len(got) != 2 || got[0].ID() != box[0].ID || got[1].ID() != box[2].ID {
		t.Fatal(got)
	}
	box[0].Status = checkPaste
	if got := box.pending(agents); len(got) != 2 || got[0].ID() != box[1].ID {
		t.Fatal("retried an uncertain submission", got)
	}
	agents[1].PID = "21"
	agents[2].JobState = "running"
	if len(box.pending(agents)) != 0 {
		t.Fatal("selected a replacement or worker")
	}
	agents[1].PID = "20"
	agents[0].PID = "11"
	if len(box.pending(agents)) != 0 {
		t.Fatal("original sender gone")
	}
}

func TestSessionLimits(t *testing.T) {
	var box mailbox
	now := time.Now()
	a := sessionPeer{ID: "a"}
	for _, text := range []string{"", " \t", "\x1b[31m", "abc\x00", strings.Repeat("é", 2049)} {
		if _, err := box.enqueue(a, sessionSend{To: "b", Message: text}, now); err == nil {
			t.Fatal("accepted invalid message", len(text))
		}
	}
	for range 4 {
		if _, err := box.enqueue(a, sessionSend{To: "b", Message: "ping"}, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := box.enqueue(sessionPeer{ID: "c"}, sessionSend{To: "b", Message: "flood"}, now); err == nil {
		t.Fatal("recipient queue limit")
	}
	if _, err := box.enqueue(a, sessionSend{To: "c", Message: "flood"}, now); err == nil {
		t.Fatal("sender limit")
	}
	if _, err := box.enqueue(a, sessionSend{To: "c", Message: "okay"}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
}

func TestSessionMailboxReservesAnswers(t *testing.T) {
	now := time.Now()
	var box mailbox
	for i := range maxMessages / 2 {
		sender := sessionPeer{ID: fmt.Sprint("sender", i)}
		to := fmt.Sprint("receiver", i)
		if _, err := box.enqueue(sender, sessionSend{To: to, Message: "ping", RequestReply: true}, now); err != nil {
			t.Fatal(err)
		}
		box[i].Status = submitted
	}
	if _, err := box.enqueue(sessionPeer{ID: "new"}, sessionSend{To: "target", Message: "note"}, now); err == nil {
		t.Fatal("consumed reserved space")
	}
	for _, q := range box {
		if _, err := box.enqueue(sessionPeer{ID: q.To}, sessionSend{To: q.From.ID, Message: "pong", ReplyTo: q.ID}, now); err != nil {
			t.Fatal(err)
		}
	}
	if len(box) != maxMessages {
		t.Fatal(len(box))
	}
}
