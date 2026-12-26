package provider

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// A pane inherits the tmux server's environment, which can differ from the
// sidebar's. Filter at the point of exec, including on every worker revision.
var apiEnv = map[string][]string{
	"claude":   {"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY", "ANTHROPIC_FOUNDRY_API_KEY"},
	"codex":    {"OPENAI_API_KEY", "CODEX_API_KEY", "OPENAI_BASE_URL", "OPENAI_API_BASE", "OPENAI_API_KEY_PATH"},
	"agy":      {"GEMINI_API_KEY", "GOOGLE_API_KEY", "GOOGLE_GENAI_USE_VERTEXAI", "ANTIGRAVITY_API_KEY", "AGY_API_KEY"},
	"opencode": {"OPENCODE_API_KEY", "OPENCODE_GO_API_KEY", "OPENCODE_AUTH_CONTENT", "OPENROUTER_API_KEY", "GROQ_API_KEY", "MISTRAL_API_KEY", "DEEPSEEK_API_KEY", "XAI_API_KEY", "AZURE_OPENAI_API_KEY"},
	"grok":     {"XAI_API_KEY", "GROK_API_KEY", "XAI_MANAGEMENT_API_KEY", "GROK_AUTH_TOKEN"},
}

// OpenCode can use keys from multiple vendors. The other opt-ins cover
// only that CLI's credentials. Preserve login tokens and unrelated variables.
func Environment(id string, allowAPI bool) []string {
	return slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		for owner, names := range apiEnv {
			if slices.Contains(names, name) {
				return !allowAPI || id != "opencode" && id != owner
			}
		}
		return false
	})
}

func RedactCredentials(message string) string {
	for _, names := range apiEnv {
		for _, name := range names {
			if !strings.HasSuffix(name, "_KEY") && !strings.HasSuffix(name, "_TOKEN") {
				continue
			}
			if v := os.Getenv(name); v != "" {
				message = strings.ReplaceAll(message, v, "[redacted]")
			}
		}
	}
	if v := os.Getenv("CLAUDE_CODE_OAUTH_TOKEN"); v != "" {
		message = strings.ReplaceAll(message, v, "[redacted]")
	}
	return message
}

// AuthSource contains only fixed strings. Never relay status output, which
// may contain email addresses, organization names and partial credentials.
type AuthSource string

const (
	Unknown     AuthSource = "login unverified"
	SignedOut   AuthSource = "signed out"
	API         AuthSource = "API or external billing"
	ClaudeLogin AuthSource = "Claude account"
	ChatGPT     AuthSource = "ChatGPT"
	GoogleLogin AuthSource = "Google account"
	GrokLogin   AuthSource = "Grok account"
	ModelLogin  AuthSource = "model-specific login unverified"
	OAuth       AuthSource = "OAuth (plan unverified)"
)

func (s AuthSource) Warning() string {
	switch s {
	case ClaudeLogin, ChatGPT, GoogleLogin, GrokLogin:
		return ""
	case API:
		return "API billing blocked. Sign in with a subscription or add this provider to billing.allow_api_keys"
	case SignedOut:
		return "signed out. Sign in with your subscription"
	default:
		return string(s) + ". Check billing in the provider CLI"
	}
}

func CheckAuth(ctx context.Context, id, path, model string, env []string) AuthSource {
	var args []string
	switch id {
	case "claude":
		args = []string{"auth", "status", "--json"}
	case "codex":
		args = []string{"login", "status"}
	case "agy":
		args = []string{"login", "--status"}
	case "grok":
		args = []string{"whoami", "--format", "json"}
	case "opencode":
		// An inline key can override the login reported by auth list.
		var cfg struct {
			Model    string
			Provider map[string]struct{ Options struct{ APIKey string } }
		}
		if json.Unmarshal([]byte(os.Getenv("OPENCODE_CONFIG_CONTENT")), &cfg) == nil {
			if model == "" {
				model = cfg.Model
			}
			vendor, _, _ := strings.Cut(model, "/")
			for name, item := range cfg.Provider {
				if item.Options.APIKey != "" && (vendor == "" || vendor == name) {
					return API
				}
			}
		}
		if !strings.Contains(model, "/") {
			return ModelLogin
		}
		args = []string{"auth", "list", "--standalone"}
	default:
		return Unknown
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = env
	cmd.WaitDelay = 250 * time.Millisecond
	// Claude emits JSON on stdout and can write unrelated warnings to
	// stderr. Codex writes its sign-in status on stderr.
	var out []byte
	var err error
	if id == "claude" || id == "grok" {
		out, err = cmd.Output()
	} else {
		out, err = cmd.CombinedOutput()
	}
	if ctx.Err() != nil {
		return Unknown
	}
	return parseAuth(id, model, string(out), err == nil)
}

func parseAuth(id, model, output string, ok bool) AuthSource {
	text := strings.ToLower(ansi.Strip(output))
	switch id {
	case "claude":
		var s struct {
			LoggedIn                              *bool
			AuthMethod, APIProvider, APIKeySource string
		}
		if json.Unmarshal([]byte(output), &s) != nil {
			return Unknown
		}
		if s.AuthMethod == "api_key" || s.APIKeySource != "" && s.APIKeySource != "none" || s.APIProvider != "" && s.APIProvider != "firstParty" {
			return API
		}
		if s.LoggedIn != nil {
			if !*s.LoggedIn {
				return SignedOut
			}
			if ok && (s.AuthMethod == "claude.ai" || s.AuthMethod == "oauth" || s.AuthMethod == "oauth_token") {
				return ClaudeLogin
			}
		}
	case "codex", "agy":
		switch {
		case strings.Contains(text, "api key"), strings.Contains(text, "api_key"), strings.Contains(text, "google cloud"):
			return API
		case strings.Contains(text, "not logged in"), strings.Contains(text, "not signed in"):
			return SignedOut
		case ok && id == "codex" && strings.Contains(text, "logged in using chatgpt"):
			return ChatGPT
		case ok && id == "agy" && (strings.Contains(text, "signed in") || strings.Contains(text, "logged in")):
			return GoogleLogin
		}
	case "opencode":
		vendor, _, _ := strings.Cut(strings.ToLower(model), "/")
		source := ModelLogin
		for line := range strings.SplitSeq(text, "\n") {
			if vendor == "" || !slices.Contains(strings.Fields(line), vendor) {
				continue
			}
			if slices.Contains(strings.Fields(line), "api") || strings.Contains(line, "api key") {
				return API
			}
			if ok && strings.Contains(line, "oauth") {
				source = OAuth
			}
		}
		return source
	case "grok":
		var s struct {
			Status          string
			IsAuthenticated *bool  `json:"isAuthenticated"`
			AuthMethod      string `json:"authMethod"`
			APIKeySource    string `json:"apiKeySource"`
		}
		if json.Unmarshal([]byte(output), &s) == nil && (s.IsAuthenticated != nil || s.Status != "") {
			method := strings.ToLower(s.AuthMethod)
			if strings.Contains(method, "api_key") || strings.Contains(method, "api key") || (s.APIKeySource != "" && s.APIKeySource != "none") {
				return API
			}
			if (s.IsAuthenticated != nil && !*s.IsAuthenticated) || strings.EqualFold(s.Status, "unauthenticated") {
				return SignedOut
			}
			if ok && (s.IsAuthenticated != nil && *s.IsAuthenticated || strings.EqualFold(s.Status, "authenticated")) {
				return GrokLogin
			}
		}
		switch {
		case strings.Contains(text, "api key"), strings.Contains(text, "api_key"):
			return API
		case strings.Contains(text, "not logged in"), strings.Contains(text, "unauthenticated"):
			return SignedOut
		case ok && (strings.Contains(text, "logged in") || strings.Contains(text, "signed in")):
			return GrokLogin
		}
	}
	return Unknown
}
