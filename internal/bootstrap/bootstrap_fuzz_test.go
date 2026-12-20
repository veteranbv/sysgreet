package bootstrap

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func FuzzPolicyAndPrompt(f *testing.F) {
	seeds := []struct {
		flagPolicy  string
		envPolicy   string
		promptInput string
		interactive bool
	}{
		{"", "", "k\n", true},
		{"", "", "o\n", true},
		{"", "", "c\n", true},
		{"", "", "keep", true},
		{"", "", "k", true},
		{"", "", "overwrite", true},
		{"", "", "x\ny\no\n", true},
		{"", "", "", true},
		{"keep", "overwrite", "o\n", true},
		{"OVERWRITE", "keep", "k\n", false},
		{"invalid", "keep", "k\n", true},
		{"", "  PROMPT  ", "c\n", false},
		{"", "bad", "k\n", false},
		{"  keep  ", "", "\n\n\n", true},
	}
	for _, s := range seeds {
		f.Add(s.flagPolicy, s.envPolicy, s.promptInput, s.interactive)
	}

	f.Fuzz(func(t *testing.T, flagPolicy, envPolicy, promptInput string, interactive bool) {
		if len(promptInput) > 512 {
			promptInput = promptInput[:512]
		}

		// ParsePolicy contract.
		for _, raw := range []string{flagPolicy, envPolicy} {
			val, err := ParsePolicy(raw)
			norm := strings.ToLower(strings.TrimSpace(raw))
			valid := norm == string(PolicyPrompt) || norm == string(PolicyKeep) || norm == string(PolicyOverwrite)
			if valid {
				if err != nil {
					t.Fatalf("ParsePolicy(%q) unexpected error: %v", raw, err)
				}
				if string(val) != norm {
					t.Fatalf("ParsePolicy(%q) = %q, want %q", raw, val, norm)
				}
			} else {
				if !errors.Is(err, ErrInvalidPolicy) {
					t.Fatalf("ParsePolicy(%q) err = %v, want ErrInvalidPolicy", raw, err)
				}
			}
		}

		// ResolvePolicy precedence contract.
		res, err := ResolvePolicy(flagPolicy, envPolicy, interactive)
		switch {
		case flagPolicy != "":
			wantVal, wantErr := ParsePolicy(flagPolicy)
			if (err == nil) != (wantErr == nil) {
				t.Fatalf("ResolvePolicy(%q, %q, %v) err=%v, ParsePolicy(flag) err=%v", flagPolicy, envPolicy, interactive, err, wantErr)
			}
			if err == nil && (res.Value != wantVal || res.Source != PolicySourceFlag) {
				t.Fatalf("ResolvePolicy flag mismatch: %+v", res)
			}
		case envPolicy != "":
			wantVal, wantErr := ParsePolicy(envPolicy)
			if (err == nil) != (wantErr == nil) {
				t.Fatalf("ResolvePolicy(%q, %q, %v) err=%v, ParsePolicy(env) err=%v", flagPolicy, envPolicy, interactive, err, wantErr)
			}
			if err == nil && (res.Value != wantVal || res.Source != PolicySourceEnv) {
				t.Fatalf("ResolvePolicy env mismatch: %+v", res)
			}
		default:
			if err != nil {
				t.Fatalf("ResolvePolicy default failed: %v", err)
			}
			want := PolicyPrompt
			if !interactive {
				want = PolicyKeep
			}
			if res.Value != want || res.Source != PolicySourceDefault {
				t.Fatalf("ResolvePolicy default = %+v, want %q/%q", res, want, PolicySourceDefault)
			}
		}

		// PromptForOverwrite contract: always terminates, never writes to stdout,
		// and handles trailing input without a final newline identically to with one.
		var stdout, stderr bytes.Buffer
		outcome, err := PromptForOverwrite(IO{
			Stdin:  strings.NewReader(promptInput),
			Stdout: &stdout,
			Stderr: &stderr,
		}, "config.yaml")
		if err != nil {
			t.Fatalf("PromptForOverwrite(%q) unexpected error: %v", promptInput, err)
		}
		if stdout.Len() != 0 {
			t.Fatalf("PromptForOverwrite wrote to stdout: %q", stdout.String())
		}
		switch outcome.Decision {
		case PromptKeep, PromptOverwrite, PromptCancel:
		default:
			t.Fatalf("PromptForOverwrite(%q) returned invalid decision %q", promptInput, outcome.Decision)
		}

		// Appending a trailing newline must yield the same decision as EOF on
		// the final line (provided no extra valid choice follows).
		if !strings.HasSuffix(promptInput, "\n") {
			var out2, err2 bytes.Buffer
			outcomeNL, err := PromptForOverwrite(IO{
				Stdin:  strings.NewReader(promptInput + "\n"),
				Stdout: &out2,
				Stderr: &err2,
			}, "config.yaml")
			if err != nil {
				t.Fatalf("PromptForOverwrite(%q+NL) error: %v", promptInput, err)
			}
			if outcome.Decision != outcomeNL.Decision {
				t.Fatalf("PromptForOverwrite trailing-EOF mismatch for %q: without NL=%q, with NL=%q",
					promptInput, outcome.Decision, outcomeNL.Decision)
			}
		}
	})
}
