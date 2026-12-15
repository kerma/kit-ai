package kit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mark3labs/kit/internal/models"

	"github.com/spf13/viper"
)

// testCatalogModel must exist in the embedded model catalog: per-model
// settings only apply to models that LookupModelForSettings resolves.
const testCatalogModel = "openai/gpt-4o"

func requireCatalogModel(t *testing.T, model string) {
	t.Helper()
	if models.LookupModelForSettings(model) == nil {
		t.Fatalf("test model %q is not in the model catalog; pick another catalog model", model)
	}
}

// TestPerModelSystemPromptEmptyFileReplacesDefault guards the behaviour kept
// by the New split (#122): a per-model systemPrompt that is configured but
// resolves to empty content (an empty file) still replaces the built-in
// default base prompt instead of being ignored.
func TestPerModelSystemPromptEmptyFileReplacesDefault(t *testing.T) {
	const model = testCatalogModel
	requireCatalogModel(t, model)

	emptyFile := filepath.Join(t.TempDir(), "empty-prompt.md")
	if err := os.WriteFile(emptyFile, []byte("  \n"), 0o600); err != nil {
		t.Fatalf("write prompt file: %v", err)
	}

	v := viper.New()
	v.Set("model", model)
	v.Set("system-prompt", defaultSystemPrompt)
	v.Set("modelSettings", map[string]any{
		model: map[string]any{"systemPrompt": emptyFile},
	})

	p, ok := perModelSystemPrompt(v)
	if !ok {
		t.Fatalf("perModelSystemPrompt ok = false, want true for a configured prompt")
	}
	if p != "" {
		t.Fatalf("perModelSystemPrompt = %q, want empty content", p)
	}

	rc := &resolvedConfig{}
	buildSystemPrompt(v, &Options{}, rc)

	if rc.basePrompt != "" {
		t.Errorf("basePrompt = %q, want empty (per-model prompt must replace the default)", rc.basePrompt)
	}
	if strings.Contains(v.GetString("system-prompt"), defaultSystemPrompt) {
		t.Errorf("composed system prompt still contains the built-in default")
	}
}

// TestDefaultPromptReflectsEnabledTools verifies that the built-in default
// system prompt advertises exactly the tools that are actually enabled: a tool
// removed via exclude-core-tools (or Options.CoreToolList) is not listed as
// available, and the default set is listed with real descriptions.
func TestDefaultPromptReflectsEnabledTools(t *testing.T) {
	// Excluding shell: the generated default must not advertise it, while
	// the default head and tail (guidelines) are preserved.
	v := viper.New()
	v.Set("system-prompt", defaultSystemPrompt)
	v.Set("exclude-core-tools", []string{"shell"})
	rc := &resolvedConfig{}
	if err := resolveToolConfig(v, &Options{}, rc); err != nil {
		t.Fatalf("resolveToolConfig: %v", err)
	}
	buildSystemPrompt(v, &Options{}, rc)

	prompt := rc.basePrompt
	if !strings.HasPrefix(prompt, defaultSystemPromptHead) {
		t.Errorf("prompt lacks the default head:\n%s", prompt)
	}
	if strings.Contains(prompt, "- shell:") {
		t.Errorf("excluded shell is still advertised:\n%s", prompt)
	}
	if !strings.Contains(prompt, "- read: Read the contents of a file.") {
		t.Errorf("enabled read tool is missing from the tool list:\n%s", prompt)
	}
	if !strings.Contains(prompt, defaultSystemPromptTail) {
		t.Errorf("prompt lacks the default guidelines tail:\n%s", prompt)
	}

	// Full default set: every default core tool is listed, none missing.
	v2 := viper.New()
	v2.Set("system-prompt", defaultSystemPrompt)
	rc2 := &resolvedConfig{}
	if err := resolveToolConfig(v2, &Options{}, rc2); err != nil {
		t.Fatalf("resolveToolConfig: %v", err)
	}
	buildSystemPrompt(v2, &Options{}, rc2)
	for _, name := range rc2.toolList {
		if !strings.Contains(rc2.basePrompt, "- "+name+":") {
			t.Errorf("enabled tool %q missing from the default prompt:\n%s", name, rc2.basePrompt)
		}
	}
}

// TestDefaultSystemPromptWithToolsStandalone exercises the generator directly
// with a custom tool set, confirming ordering and per-tool summaries.
func TestDefaultSystemPromptWithToolsStandalone(t *testing.T) {
	prompt := defaultSystemPromptWithTools([]string{"read", "grep"})
	if !strings.Contains(prompt, "- read: Read the contents of a file.") {
		t.Errorf("read summary wrong:\n%s", prompt)
	}
	if !strings.Contains(prompt, "- grep: Search file contents for a pattern.") {
		t.Errorf("grep summary wrong:\n%s", prompt)
	}
	if strings.Contains(prompt, "- shell:") {
		t.Errorf("unrequested tool shell advertised:\n%s", prompt)
	}
}

// TestFirstSentence checks the sentence-boundary split used for tool summaries.
func TestFirstSentence(t *testing.T) {
	cases := map[string]string{
		"Read a file. Output is capped.":                            "Read a file.",
		"Line one.\nLine two":                                       "Line one.",
		"Single sentence no period":                                 "Single sentence no period",
		"Trailing period.":                                          "Trailing period.",
		"First. Second. Third.":                                     "First.",
		"Spawn a subagent to perform a task autonomously.\n\nMore.": "Spawn a subagent to perform a task autonomously.",
	}
	for in, want := range cases {
		if got := firstSentence(in); got != want {
			t.Errorf("firstSentence(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestPerModelSystemPromptNotConfigured checks that the default base prompt
// stays in place when the model has no per-model systemPrompt.
func TestPerModelSystemPromptNotConfigured(t *testing.T) {
	requireCatalogModel(t, testCatalogModel)

	v := viper.New()
	v.Set("model", testCatalogModel)
	v.Set("system-prompt", defaultSystemPrompt)

	if _, ok := perModelSystemPrompt(v); ok {
		t.Fatalf("perModelSystemPrompt ok = true, want false when nothing is configured")
	}

	rc := &resolvedConfig{}
	buildSystemPrompt(v, &Options{}, rc)
	// The built-in default is regenerated with the enabled core tools, so it
	// starts with the default head and lists the default tools; it is no
	// longer byte-identical to the identity constant.
	if rc.basePrompt == defaultSystemPrompt {
		t.Errorf("basePrompt = the raw identity constant; want the tool-aware regenerated default")
	}
	if !strings.HasPrefix(rc.basePrompt, defaultSystemPromptHead) {
		t.Errorf("basePrompt = %q, want the built-in default head", rc.basePrompt)
	}
}
