package delegate

import (
	"context"
	"errors"
	"time"

	"github.com/varunshoor/aimux/internal/termtext"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type waitRequest struct {
	ID             string `json:"id" jsonschema:"ID returned by the spawn tool"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty" jsonschema:"Maximum seconds to wait (1–300). Defaults to 45. The worker continues after timeout."`
}

const waitHint = " Returns early on completion or failure. If still running, call this tool again without a shell sleep."

func (c Caller) waitTools(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{Name: "agent_wait", Description: "Wait for a delegated job and report its status and progress." + waitHint}, func(ctx context.Context, req *mcp.CallToolRequest, in waitRequest) (*mcp.CallToolResult, job, error) {
		var result job
		err := waitForJobs(ctx, req, in.TimeoutSeconds, func() ([]job, error) {
			var err error
			result, err = c.lookup(in.ID)
			return []job{result}, err
		})
		return nil, result, err
	})
	mcp.AddTool(s, &mcp.Tool{Name: "swarm_wait", Description: "Wait for all live swarm members and report their status and progress." + waitHint}, func(ctx context.Context, req *mcp.CallToolRequest, in waitRequest) (*mcp.CallToolResult, swarmRun, error) {
		var result swarmRun
		err := waitForJobs(ctx, req, in.TimeoutSeconds, func() ([]job, error) {
			var err error
			result, err = c.swarmControl("swarm_status", in.ID)
			return result.Jobs, err
		})
		return nil, result, err
	})
}

// Progress notifications belong only to this outstanding MCP request.
// Continue checking ownership on every poll, including after a revision.
func waitForJobs(ctx context.Context, req *mcp.CallToolRequest, seconds int, read func() ([]job, error)) error {
	if seconds == 0 {
		seconds = 45
	}
	if seconds < 1 || seconds > 300 {
		return errors.New("timeout_seconds must be between 1 and 300")
	}
	deadline := time.Now().Add(time.Duration(seconds) * time.Second)
	token := req.Params.GetProgressToken()
	last := map[string]string{}
	var sequence float64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		jobs, err := read()
		if err != nil {
			return err
		}
		running := false
		for _, j := range jobs {
			running = running || j.Status == "running"
			if token == nil {
				continue
			}
			message := j.Provider + " " + j.ID
			if j.SwarmLabel != "" {
				message = termtext.Title(j.SwarmLabel) + " · " + message
			}
			if j.Label != "" {
				message += " · " + termtext.Title(j.Label)
			}
			message += " · " + j.Status
			if j.Status == "running" && j.Progress != "" {
				message += " · " + FirstActivity(j.Progress)
			}
			if last[j.ID] == message {
				continue
			}
			last[j.ID] = message
			sequence++
			// Notification delivery is best effort. The tool response remains authoritative.
			_ = req.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Progress: sequence, Message: message})
		}
		remaining := time.Until(deadline)
		if !running || remaining <= 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(min(400*time.Millisecond, remaining)):
		}
	}
}
