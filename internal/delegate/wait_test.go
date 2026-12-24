package delegate

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestWaitForJobs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		req := &mcp.CallToolRequest{Params: &mcp.CallToolParamsRaw{}}
		running := func() ([]job, error) {
			return []job{{Status: "running"}}, nil
		}
		start := time.Now()
		err := waitForJobs(t.Context(), req, 0, running)
		if err != nil || time.Since(start) != 45*time.Second {
			t.Fatalf("default wait took %s, error %v", time.Since(start), err)
		}

		// One member has finished but the other is still running. Its
		// failure must end the wait without using the whole timeout.
		start = time.Now()
		err = waitForJobs(t.Context(), req, 300, func() ([]job, error) {
			status := "running"
			if time.Since(start) >= time.Second {
				status = "failed"
			}
			return []job{{Status: "completed"}, {Status: status}}, nil
		})
		if elapsed := time.Since(start); err != nil || elapsed < time.Second || elapsed > 1400*time.Millisecond {
			t.Fatalf("wait after failure took %s, error %v", elapsed, err)
		}

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		time.AfterFunc(50*time.Millisecond, cancel)
		start = time.Now()
		err = waitForJobs(ctx, req, 300, running)
		if !errors.Is(err, context.Canceled) || time.Since(start) != 50*time.Millisecond {
			t.Fatalf("cancelled wait took %s, error %v", time.Since(start), err)
		}
	})
}
