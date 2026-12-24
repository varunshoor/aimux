package delegate

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
)

// The mailbox lives on the owning tmux session so parked panes and separate
// stdio servers see the same queue. No message history is written to disk.
type mailbox []sessionMessage

type sessionMessage struct {
	ID           string      `json:"id"`
	From         sessionPeer `json:"from"`
	To           string      `json:"to"`
	Message      string      `json:"message"`
	RequestReply bool        `json:"request_reply,omitempty"`
	ReplyTo      string      `json:"reply_to,omitempty"`
	Replied      bool        `json:"replied,omitempty"`
	Status       string      `json:"status"`
	Created      int64       `json:"created_unix"`
}

const (
	queued      = "queued"
	read        = "read"
	submitted   = "submitted"
	checkPaste  = "check_recipient"
	maxMessages = 32
)

func (box mailbox) find(id string) *sessionMessage {
	for i := range box {
		if box[i].ID == id {
			return &box[i]
		}
	}
	return nil
}

func (box *mailbox) enqueue(from sessionPeer, in sessionSend, now time.Time) (sessionMessage, error) {
	var msg sessionMessage
	if len(in.Message) > 4096 || strings.ContainsRune(in.Message, 0) {
		return msg, errors.New("send 1–4096 bytes of text without NULs")
	}
	body := termtext.Message(in.Message)
	if body == "" {
		return msg, errors.New("send a nonempty message")
	}
	if in.To == "" || in.To == from.ID {
		return msg, errors.New("choose another session from session_list")
	}
	var question *sessionMessage
	if in.ReplyTo != "" {
		question = box.find(in.ReplyTo)
		if in.RequestReply || question == nil || !question.RequestReply || question.Replied || question.ReplyTo != "" ||
			question.To != from.ID || question.From.ID != in.To || question.Status == queued {
			return msg, errors.New("reply once to a received question, addressed to its original sender")
		}
	}
	// Reserve a slot for each requested answer so a box full of questions
	// can still accept replies. A reply consumes its reserved slot.
	needed := len(*box)
	if question == nil {
		needed++
	}
	if in.RequestReply {
		needed++
	}
	pending, recent := 0, 0
	for _, m := range *box {
		if m.RequestReply && !m.Replied {
			needed++
		}
		if m.Status == queued && m.To == in.To {
			pending++
		}
		if m.From.ID == from.ID && m.ReplyTo == "" && m.Created > now.Unix()-60 {
			recent++
		}
	}
	if pending >= 4 || (question == nil && recent >= 4) {
		return msg, errors.New("session message limit reached. Wait for the recipient or try again in a minute")
	}
	if needed > maxMessages {
		// Only discard older, completed exchanges. Keep recent entries
		// for the per-sender limit even if they have already been read.
		*box = slices.DeleteFunc(*box, func(m sessionMessage) bool {
			if needed > maxMessages && m.Status != queued && (!m.RequestReply || m.Replied) && m.Created <= now.Unix()-60 {
				needed--
				return true
			}
			return false
		})
		if needed > maxMessages {
			return msg, errors.New("project mailbox full. Try again later")
		}
	}
	if question != nil {
		box.find(in.ReplyTo).Replied = true
	}
	msg = sessionMessage{ID: rand.Text(), From: from, To: in.To, Message: body, RequestReply: in.RequestReply, ReplyTo: in.ReplyTo, Status: queued, Created: now.Unix()}
	*box = append(*box, msg)
	return msg, nil
}

var messageID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

func loadMailbox(session string) (mailbox, string, error) {
	if !tmux.SessionID.MatchString(session) {
		return nil, "", errors.New("invalid mailbox owner")
	}
	raw, err := tmux.Output("show-options", "-qv", "-t", session, "@aimux_mail")
	if err != nil || raw == "" {
		return nil, "", err
	}
	version, encoded, _ := strings.Cut(raw, ".")
	data, err := base64.RawURLEncoding.DecodeString(encoded)
	var box mailbox
	if err != nil || !messageID.MatchString(version) || json.Unmarshal(data, &box) != nil || len(box) > maxMessages {
		return nil, "", errors.New("invalid project mailbox")
	}
	return box, version, nil
}

// Compare and replace in one tmux command queue. This arbitrates concurrent
// sends, inbox reads and delivery reservations, including during a reload.
// Use stdin to avoid the tmux argv size limit. Only a validated session ID,
// revision and generated base64 data may appear in these tmux commands.
func saveMailbox(session, version string, box mailbox) (bool, error) {
	if !tmux.SessionID.MatchString(session) || (version != "" && !messageID.MatchString(version)) {
		return false, errors.New("invalid mailbox revision")
	}
	data, err := json.Marshal(box)
	if err != nil {
		return false, err
	}
	value := rand.Text() + "." + base64.RawURLEncoding.EncodeToString(data)
	write := fmt.Sprintf("set-option -t '%s' @aimux_mail %s", session, value)
	if len(box) == 0 {
		write = fmt.Sprintf("set-option -ut '%s' @aimux_mail", session)
	}
	script := fmt.Sprintf("if-shell -F -t '%s:' '#{==:#{=26:#{@aimux_mail}},%s}' { %s ; display-message -p saved } { display-message -p changed }\n", session, version, write)
	cmd := exec.Command("tmux", "source-file", "-")
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.Output()
	if err != nil || (string(out) != "saved\n" && string(out) != "changed\n") {
		return false, errors.New("cannot update project mailbox")
	}
	return string(out) == "saved\n", nil
}

// edit may be replayed after a concurrent change. Never touch a terminal
// inside it. A successful reservation must precede the first paste.
func updateMailbox(session string, edit func(*mailbox) (bool, error)) error {
	for range 8 {
		box, version, err := loadMailbox(session)
		if err != nil {
			return err
		}
		before := len(box)
		cutoff := time.Now().Add(-30 * time.Minute).Unix()
		box = slices.DeleteFunc(box, func(m sessionMessage) bool { return m.Created <= cutoff })
		dirty, err := edit(&box)
		if err != nil || !dirty && before == len(box) {
			return err
		}
		if saved, err := saveMailbox(session, version, box); err != nil || saved {
			return err
		}
	}
	return errors.New("project mailbox busy. Try again")
}
