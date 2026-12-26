package delegate

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/varunshoor/aimux/internal/agent"
	"github.com/varunshoor/aimux/internal/config"
	"github.com/varunshoor/aimux/internal/provider"
	"github.com/varunshoor/aimux/internal/termtext"
	"github.com/varunshoor/aimux/internal/tmux"
	"github.com/varunshoor/aimux/internal/worktree"

	"github.com/charmbracelet/x/ansi"
)

// Launch detached in the owning session so tmux supplies the project's
// environment, even when the requesting agent is itself parked.
func (c Caller) startWorker(ctx context.Context, w worktree.Checkout, in taskRequest) (job, error) {
	if now, err := currentCaller(); err != nil || now != c {
		return job{}, errors.New("caller closed")
	}
	parent, first, err := c.workerGroup()
	if err != nil {
		return job{}, err
	}
	if err := w.Describe(parent.Title, in.Provider); err != nil {
		return job{}, err
	}
	child := agent.Lineage{Name: strings.TrimPrefix(w.Branch, "aimux/"), Group: parent.Group, Title: parent.Title, Renamed: parent.Renamed, Parent: c.pane, Dir: w.Dir, Branch: w.Branch}
	return c.launchWorker(ctx, child, in, parent, first)
}

func (c Caller) workerGroup() (agent.Lineage, bool, error) {
	encoded, err := tmux.Output("show-options", "-pqv", "-t", c.pane, "@aimux_fork")
	if err != nil {
		return agent.Lineage{}, false, err
	}
	parent := agent.DecodeLineage(encoded)
	first := parent.Group == ""
	if first {
		title, _ := tmux.Output("show-options", "-pqv", "-t", c.pane, "@aimux_label")
		renamed := title != ""
		if title == "" {
			screen, _ := tmux.Output("capture-pane", "-pJ", "-t", c.pane)
			title = termtext.PromptTitle(screen)
		}
		if title == "" {
			title = "Conversation"
		}
		parent = agent.Lineage{Group: "group:" + c.pane, Title: title, Renamed: renamed, Dir: c.dir}
	}
	return parent, first, nil
}

// Keep labels short enough to leave room for the provider and status.
// A semicolon can be a tmux command separator even in an argv element.
func workerLabel(raw string) string {
	words := strings.Fields(strings.ReplaceAll(termtext.Title(raw), ";", " "))
	return ansi.Truncate(strings.Join(words[:min(2, len(words))], " "), 24, "…")
}

// Manual tasks use the sidebar as owner. They never grant an interactive
// agent MCP access to a user-created task or attach the user's transcript.
func (c Caller) launchWorker(ctx context.Context, child agent.Lineage, in taskRequest, parent agent.Lineage, first bool) (job, error) {
	choice := in.Choice()
	exe, err := os.Executable()
	if err != nil {
		return job{}, err
	}
	poolSession, err := tmux.PoolID()
	if err != nil {
		return job{}, err
	}
	if poolSession == "" {
		poolSession, err = tmux.Output("new-session", "-dP", "-F", "#{session_id}", "-s", tmux.Pool, "-n", "init", "/bin/sleep", "2")
		if err != nil {
			return job{}, err
		}
		if err = tmux.Run("set-option", "-t", poolSession, "@aimux_pool", "1"); err != nil {
			return job{}, err
		}
	}
	args := append([]string{"new-window", "-dP", "-t", c.session + ":", "-F", "#{pane_id}", "-n", "delegated", "-c", tmux.Dir(child.Dir)}, tmux.Environment()...)
	id, err := tmux.Output(append(args, exe, "worker")...)
	if err != nil {
		return job{}, err
	}
	started := false
	defer func() {
		if !started {
			_ = tmux.Run("kill-pane", "-t", id)
		}
	}()
	if err = ctx.Err(); err != nil {
		return job{}, err
	}
	opts := []string{"move-window", "-d", "-s", id, "-t", poolSession + ":",
		";", "set-option", "-p", "-t", id, "@aimux_job", c.pane,
		";", "set-option", "-p", "-t", id, "@aimux_fork", child.Encode(),
		";", "set-option", "-p", "-t", id, "@aimux_provider", in.Provider,
		";", "set-option", "-pt", id, "@aimux_model", choice.ID,
		";", "set-option", "-pt", id, "@aimux_effort", choice.Effort,
		";", "set-option", "-p", "-t", id, "@aimux_job_state", "running",
		";", "set-option", "-p", "-t", id, "@aimux_owner", c.session}
	label := workerLabel(in.Label)
	if label != "" {
		opts = append(opts, ";", "set-option", "-pt", id, "@aimux_label", label)
	}
	if first {
		opts = append(opts, ";", "set-option", "-p", "-t", c.pane, "@aimux_fork", parent.Encode(), ";", "set-option", "-pu", "-t", c.pane, "@aimux_label")
	}
	// The final option releases the waiting worker. Only encoded data travels
	// through tmux and no prompt is ever interpolated in a shell command.
	if child.Swarm == "" {
		opts = append(opts, ";", "set-option", "-p", "-t", id, "@aimux_task", base64.RawURLEncoding.EncodeToString([]byte(in.Task)))
	} else if child.TaskKey == "" {
		// Retain the common objective on live MCP members, separate from
		// any later revisions. The launch barrier still uses @aimux_task.
		opts = append(opts, ";", "set-option", "-pt", id, "@aimux_swarm_task", base64.RawURLEncoding.EncodeToString([]byte(in.Task)))
	}
	if err = tmux.Run(opts...); err != nil {
		return job{}, err
	}
	started = true
	return job{Swarm: child.Swarm, SwarmLabel: child.SwarmName, Mode: child.Mode, ID: id, Provider: in.Provider, Model: choice.ID, Effort: choice.Effort, Label: label, Status: "running", Directory: child.Dir, Branch: child.Branch}, nil
}

func workerCommand(ctx context.Context, providerID, task string, choice provider.Choice) (*exec.Cmd, error) {
	cmd, _, err := workerCommandForAccount(ctx, providerID, task, choice, "")
	return cmd, err
}

func workerCommandForAccount(ctx context.Context, providerID, task string, choice provider.Choice, agyAccount string) (*exec.Cmd, string, error) {
	prompt := "Delegated coding task in this worktree. Stay in this checkout. Report findings and changes when done.\n\n" + task
	adapter, ok := provider.Builtin(providerID).(provider.Worker)
	if !ok {
		return nil, "", errors.New("unsupported worker provider")
	}
	args, err := adapter.WorkerArgs(prompt, choice)
	if err != nil {
		return nil, "", err
	}
	cmd := exec.CommandContext(ctx, providerID, args...)
	cfg, err := config.Load()
	if err != nil {
		return nil, "", errors.New("cannot load AIMux billing settings. Check aimux doctor")
	}
	allow := cfg.AllowAPI(providerID, true)
	cmd.Args = provider.PermissionArgs(providerID, cmd.Args, cfg.PermissionMode(providerID), true)
	cmd.Args = provider.CompactionArgs(providerID, cmd.Args, cfg.Compaction.Policy(), true)
	cmd.Env = provider.Environment(providerID, allow)
	cmd.Env = provider.CompactionEnv(providerID, cmd.Env, cfg.Compaction.Policy())
	usedAccount := ""
	if providerID == "agy" {
		account := provider.ActiveAgyAccount(cfg.Agy.Accounts, cfg.Agy.ActiveAccount)
		if agyAccount != "" {
			for _, a := range provider.ResolveAgyAccounts(cfg.Agy.Accounts) {
				if a.Name == agyAccount {
					account = a
					break
				}
			}
		} else if cfg.Agy.AutoSwitch {
			needSwitch := false
			if _, limited := provider.AccountCooldown(account.Name); limited {
				needSwitch = true
			} else if len(provider.ResolveAgyAccounts(cfg.Agy.Accounts)) > 1 {
				if q, qErr := provider.CheckAgyQuota(ctx, cmd.Path, account, allow); qErr == nil && q.Exhausted(choice.ID, cfg.Agy.SwitchThresholdPercent) {
					_ = provider.MarkAgyAccountLimited(account.Name, q.ResetAt)
					needSwitch = true
				}
			}
			if needSwitch {
				if next, _, ok := provider.NextHealthyAgyAccount(ctx, cmd.Path, account.Name, choice.ID, cfg.Agy.Accounts, cfg.Agy.SwitchThresholdPercent, allow); ok {
					account = next
					_, _ = provider.SetActiveAgyAccount(account.Name, cfg.Agy.Accounts)
				}
			}
		}
		usedAccount = account.Name
		if pane := os.Getenv("TMUX_PANE"); tmux.PaneID.MatchString(pane) && usedAccount != "" {
			_ = tmux.Run("set-option", "-p", "-t", pane, "@aimux_account", usedAccount)
		}
		cmd.Env, err = provider.AgyAccountEnv(cmd.Env, account)
		if err != nil {
			return nil, usedAccount, err
		}
	}
	if !allow {
		source := provider.CheckAuth(ctx, providerID, cmd.Path, choice.ID, cmd.Env)
		if source == provider.API || source == provider.SignedOut {
			return nil, usedAccount, errors.New(source.Warning())
		}
		if warning := source.Warning(); warning != "" {
			fmt.Println("AIMux ·", warning)
		}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	return cmd, usedAccount, nil
}

// Bound the result in memory even when a provider prints a large log.
type outputTail []byte

func (b *outputTail) Write(p []byte) (int, error) {
	const limit = 8192
	n := len(p)
	if n >= limit {
		*b = append((*b)[:0], p[n-limit:]...)
	} else {
		if excess := len(*b) + n - limit; excess > 0 {
			*b = (*b)[excess:]
		}
		*b = append(*b, p...)
	}
	return n, nil
}

func (b outputTail) text() string {
	for len(b) > 0 && !utf8.RuneStart(b[0]) {
		b = b[1:]
	}
	lines := strings.Split(ansi.Strip(strings.ToValidUTF8(string(b), "")), "\n")
	for i := range lines {
		lines[i] = termtext.Clean(lines[i])
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// RunWorker executes one provider turn in a managed worker pane.
func RunWorker() error {
	pane := os.Getenv("TMUX_PANE")
	if !tmux.PaneID.MatchString(pane) {
		return errors.New("no worker pane")
	}
	if err := tmux.Run("set-option", "-p", "-t", pane, "@aimux_can_revise", "1"); err != nil {
		return err
	}
	input := bufio.NewReader(os.Stdin)
	for {
		if err := workerTurn(); err != nil {
			return err
		}
		if _, err := input.ReadString('\n'); err != nil {
			return nil
		}
		if task, err := tmux.Output("show-options", "-pqv", "-t", pane, "@aimux_task"); err != nil || task == "" {
			return err
		}
	}
}

func workerTurn() error {
	pane := os.Getenv("TMUX_PANE")
	if !tmux.PaneID.MatchString(pane) {
		return errors.New("no worker pane")
	}
	var fields []string
	for i := 0; i < 100; i++ {
		row, err := tmux.Output("display-message", "-p", "-t", pane, "#{@aimux_job} #{@aimux_provider} #{@aimux_task}")
		if err != nil {
			return err
		}
		fields = strings.Fields(row)
		if len(fields) == 3 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if len(fields) != 3 || !tmux.PaneID.MatchString(fields[0]) {
		return errors.New("worker setup timed out")
	}
	providerID := fields[1]
	raw, err := base64.RawURLEncoding.DecodeString(fields[2])
	if err != nil {
		return err
	}
	_ = tmux.Run("set-option", "-pu", "-t", pane, "@aimux_task")
	interrupted, stop := signal.NotifyContext(context.Background(), syscall.SIGHUP, syscall.SIGTERM, os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(interrupted, 30*time.Minute)
	defer cancel()
	encoded, err := tmux.Output("show-options", "-pqv", "-t", pane, "@aimux_fork")
	if err != nil {
		return err
	}
	member := agent.DecodeLineage(encoded)
	key := member.TaskKey
	var record Task
	if key != "" {
		record, err = LoadTask(key)
		if err != nil || record.Provider != providerID || record.Prompt != string(raw) || record.Status != "running" {
			return errors.New("Task record unavailable")
		}
	}
	if key == "" {
		choice, e := tmux.Output("display-message", "-pt", pane, "#{@aimux_model}\t#{@aimux_effort}")
		if e != nil {
			return e
		}
		record.Choice.ID, record.Choice.Effort, _ = strings.Cut(choice, "\t")
	}
	task := string(raw)
	if member.Mode == "review" || record.ReviewOnly {
		task = "Independent review only. Do not edit files or create commits. Report actionable findings with file and line references, risks and missing tests.\n\n" + task
	}
	fmt.Printf("Delegated to %s\n\n", providerID)
	for line := range strings.SplitSeq(string(raw), "\n") {
		fmt.Println(termtext.Clean(line))
	}
	fmt.Println("\nWorking…")
	var diagnostic outputTail
	output := workerStream{pane: pane}
	cmd, usedAccount, err := workerCommandForAccount(ctx, providerID, task, record.Choice, "")
	if err == nil {
		stopProgress := output.startProgress()
		output.report("Starting " + provider.DisplayName(providerID))
		cmd.Stdout = &output
		cmd.Stderr = &diagnostic
		err = cmd.Run()
		stopProgress()
	}
	status, result := output.outcome(ctx, err, diagnostic, key != "")
	// Automatic agy account failover with compacted context rollover when a
	// subagent/worker hits quota or rate limits.
	if providerID == "agy" && status == "failed" && ctx.Err() == nil && (provider.IsQuotaLimitError(result) || provider.IsQuotaLimitError(diagnostic.text())) {
		if cfg, cfgErr := config.Load(); cfgErr == nil && cfg.Agy.AutoSwitch {
			path, _ := exec.LookPath("agy")
			allow := cfg.AllowAPI("agy", true)
			var resetAt time.Time
			for _, acct := range provider.ResolveAgyAccounts(cfg.Agy.Accounts) {
				if acct.Name == usedAccount {
					if q, qErr := provider.CheckAgyQuota(ctx, path, acct, allow); qErr == nil {
						resetAt = q.ResetAt
					}
					break
				}
			}
			_ = provider.MarkAgyAccountLimited(usedAccount, resetAt)
			if next, _, ok := provider.NextHealthyAgyAccount(ctx, path, usedAccount, record.Choice.ID, cfg.Agy.Accounts, cfg.Agy.SwitchThresholdPercent, allow); ok {
				_, _ = provider.SetActiveAgyAccount(next.Name, cfg.Agy.Accounts)
				rolloverTask := buildWorkerRolloverTask(task, output.conversationID, output.recent, cfg.Compaction.MaxHandoffBytes)
				fmt.Printf("\nAIMux · agy quota reached on %s · compacting context and switching to account %s…\n", usedAccount, next.Name)
				diagnostic = nil
				output = workerStream{pane: pane}
				cmd, _, err = workerCommandForAccount(ctx, providerID, rolloverTask, record.Choice, next.Name)
				if err == nil {
					stopProgress := output.startProgress()
					output.report("Rollover agy (" + next.Name + ")")
					cmd.Stdout = &output
					cmd.Stderr = &diagnostic
					err = cmd.Run()
					stopProgress()
				}
				status, result = output.outcome(ctx, err, diagnostic, key != "")
			}
		}
	}
	if key == "" && status == "failed" {
		// Save the exact failed turn before publishing its terminal state.
		// Do not put MCP prompts in manual task history or tool results.
		if err := tmux.Run("set-option", "-pt", pane, "@aimux_retry_task", fields[2]); err != nil {
			return err
		}
	}
	if key != "" {
		if err := record.finish(status, result); err != nil {
			status = "failed"
			result += "\nUnable to save task result: " + err.Error()
		}
	}
	fmt.Printf("\n%s\n\n%s · x in the sidebar closes this job\n", result, status)
	return publishResult(pane, status, result)
}

// Keep each tmux command below its message limit. Readers only consume the
// result once the terminal state and event ID are published with the last part.
func publishResult(pane, status, result string) error {
	const chunk = 8192
	data := base64.RawURLEncoding.EncodeToString([]byte(result))
	flags := "-p"
	for len(data) > chunk {
		if err := tmux.Run("set-option", flags, "-t", pane, "@aimux_result", data[:chunk]); err != nil {
			return err
		}
		flags, data = "-ap", data[chunk:]
	}
	return tmux.Run("set-option", "-pu", "-t", pane, "@aimux_progress", ";", "set-option", flags, "-t", pane, "@aimux_result", data,
		";", "set-option", "-p", "-t", pane, "@aimux_job_event", fmt.Sprint(time.Now().UnixNano()),
		";", "set-option", "-p", "-t", pane, "@aimux_job_state", status)
}

func (s *workerStream) outcome(ctx context.Context, err error, diagnostic outputTail, manual bool) (string, string) {
	answer := s.result() // flush the final event, including an unterminated line
	if ctx.Err() != nil {
		return "failed", ctx.Err().Error()
	}
	if err == nil && !s.failed && (!s.structured || answer != "") {
		return "completed", answer
	}
	// Claude can emit the actual API failure on stdout and only an unrelated
	// connector warning on stderr. Never treat a partial answer as an error.
	message := s.failure.text()
	if message == "" {
		switch {
		case err != nil:
			message = err.Error()
		case s.failed:
			message = "Worker reported an error"
		default:
			message = "Worker returned no final answer"
		}
		if detail := diagnostic.text(); detail != "" {
			if manual {
				message += "\n" + detail
			} else {
				// Keep raw stderr local to the worker pane, outside MCP results.
				fmt.Println(redactWorkerError(detail))
			}
		}
	}
	return "failed", redactWorkerError(message)
}

func redactWorkerError(message string) string {
	return provider.RedactCredentials(message)
}

// buildWorkerRolloverTask compacts partial work from an agy worker that hit a
// quota limit (transcript checkpoint, recent actions, and worktree diff) so the
// replacement account continues cleanly without repeating finished edits.
func buildWorkerRolloverTask(originalTask, convID string, recent []string, maxBytes int) string {
	if maxBytes <= 0 {
		maxBytes = 6000
	}
	var parts []string
	if dir, err := os.Getwd(); err == nil && dir != "" {
		if summary := workerCheckoutSummary(dir); summary != "" {
			parts = append(parts, summary)
		}
	}
	if len(recent) > 0 {
		steps := make([]string, 0, len(recent))
		for i := len(recent) - 1; i >= 0; i-- {
			if s := strings.TrimSpace(recent[i]); s != "" {
				steps = append(steps, "- "+s)
			}
		}
		if len(steps) > 0 {
			parts = append(parts, "Recent actions before quota switch:\n"+strings.Join(steps, "\n"))
		}
	}
	if convID != "" {
		if turns := provider.TranscriptTurns("agy", convID); len(turns) > 0 {
			if compacted := provider.CompactTranscript(turns, maxBytes); compacted != "" {
				parts = append(parts, compacted)
			}
		}
	}
	if len(parts) == 0 {
		return originalTask
	}
	return originalTask + "\n\n[Account rollover checkpoint — the previous agy account reached its quota limit mid-task. Review the compacted state below, keep existing worktree edits, and finish the remaining work.]\n\n" + strings.Join(parts, "\n\n")
}

func workerCheckoutSummary(dir string) string {
	var lines []string
	if status, err := worktree.Git(dir, nil, "status", "--short"); err == nil {
		if s := strings.TrimSpace(string(status)); s != "" {
			rows := strings.Split(s, "\n")
			if len(rows) > 15 {
				rows = append(rows[:15], fmt.Sprintf("... (+%d more files)", len(rows)-15))
			}
			lines = append(lines, "Modified files in this worktree:\n"+strings.Join(rows, "\n"))
		}
	}
	if diffStat, err := worktree.Git(dir, nil, "diff", "--shortstat"); err == nil {
		if s := strings.TrimSpace(string(diffStat)); s != "" {
			lines = append(lines, "Unstaged diff: "+s)
		}
	}
	return strings.Join(lines, "\n")
}
