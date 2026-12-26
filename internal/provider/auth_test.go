package provider

import (
	"slices"
	"strings"
	"testing"
)

func TestBillingEnvironment(t *testing.T) {
	keys := map[string]string{"ANTHROPIC_API_KEY": "claude", "ANTHROPIC_AUTH_TOKEN": "claude", "OPENAI_API_KEY": "codex", "CODEX_API_KEY": "codex", "GOOGLE_API_KEY": "agy", "GEMINI_API_KEY": "agy", "OPENCODE_API_KEY": "opencode", "OPENROUTER_API_KEY": "opencode", "GROK_API_KEY": "grok"}
	for k := range keys {
		t.Setenv(k, "private-"+k)
	}
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "login")
	t.Setenv("PROJECT_API_KEY", "unrelated")
	for _, id := range Names {
		for _, allow := range []bool{false, true} {
			env := Environment(id, allow)
			for k, owner := range keys {
				if got := slices.Contains(env, k+"=private-"+k); got != (allow && (owner == id || id == "opencode")) {
					t.Errorf("%s allow=%v inherited %s=%v", id, allow, k, got)
				}
				if strings.Contains(RedactCredentials("failed private-"+k), "private-") {
					t.Error("leaked", k)
				}
			}
			if !slices.Contains(env, "PROJECT_API_KEY=unrelated") || !slices.Contains(env, "CLAUDE_CODE_OAUTH_TOKEN=login") {
				t.Error("lost unrelated env or sign-in")
			}
		}
	}
}

func TestAuthSources(t *testing.T) {
	for _, tc := range []struct {
		id, output string
		want       AuthSource
	}{
		{"claude", `{"loggedIn":true,"authMethod":"claude.ai","apiProvider":"firstParty","email":"private"}`, ClaudeLogin},
		{"claude", `{"loggedIn":true,"authMethod":"api_key"}`, API},
		{"claude", `{"loggedIn":true,"authMethod":"oauth","apiKeySource":"apiKeyHelper"}`, API},
		{"claude", `{"loggedIn":false}`, SignedOut},
		{"claude", "private", Unknown},
		{"codex", "Logged in using ChatGPT", ChatGPT},
		{"codex", "Logged in using an API key - private", API},
		{"agy", "not signed in", SignedOut},
		{"agy", "Signed in as private", GoogleLogin},
		{"opencode", "vendor oauth\nother api", OAuth},
		{"opencode", "vendor api", API},
		{"opencode", "other oauth", ModelLogin},
		{"grok", `{"status":"authenticated","isAuthenticated":true}`, GrokLogin},
		{"grok", `{"status":"unauthenticated","isAuthenticated":false}`, SignedOut},
		{"grok", `{"status":"authenticated","isAuthenticated":true,"authMethod":"api_key"}`, API},
	} {
		got := parseAuth(tc.id, "vendor/sample", tc.output, true)
		if got != tc.want || strings.Contains(got.Warning(), "private") {
			t.Errorf("%s: got %s, want %s", tc.id, got, tc.want)
		}
	}
}

func TestGoogleAccountWarning(t *testing.T) {
	signedIn := parseAuth("agy", "", "Signed in as user", true)
	if signedIn != "Google account" || signedIn.Warning() != "" {
		t.Fatal("ordinary Google sign-in should not trigger a billing warning", signedIn)
	}
	for _, output := range []string{"Not signed in", "Signed in with an API key", "Google Cloud", "unknown status"} {
		if parseAuth("agy", "", output, true).Warning() == "" {
			t.Errorf("missing warning for %q", output)
		}
	}
}

func TestInlineOpenCodeKey(t *testing.T) {
	t.Setenv("OPENCODE_CONFIG_CONTENT", `{"provider":{"vendor":{"options":{"apiKey":"private"}}}}`)
	if got := CheckAuth(t.Context(), "opencode", "/missing", "vendor/sample", nil); got != API {
		t.Fatal(got)
	}
}
