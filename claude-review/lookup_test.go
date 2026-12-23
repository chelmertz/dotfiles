package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestLookupReadsAFileAtATag(t *testing.T) {
	var asked []string
	gh := func(args ...string) (string, error) {
		asked = args
		enc := base64.StdEncoding.EncodeToString([]byte("default: 'warn'\n"))
		return fmt.Sprintf(`{"type":"file","encoding":"base64","content":%q}`, enc[:8]+"\n"+enc[8:]+"\n"), nil
	}
	var out, errb strings.Builder
	if code := runLookup([]string{"actions/upload-artifact", "v7.0.2", "action.yml"}, gh, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if want := "api repos/actions/upload-artifact/contents/action.yml?ref=refs/tags/v7.0.2"; strings.Join(asked, " ") != want {
		t.Errorf("asked %q, want %q", asked, want)
	}
	if want := "actions/upload-artifact at tag v7.0.2, action.yml\n\ndefault: 'warn'\n"; out.String() != want {
		t.Errorf("printed %q, want %q", out.String(), want)
	}
}

// Whatever an instruction planted in a PR asks for, only GitHub's own
// repositories are read, only at a tag, and nothing reaches gh as a flag.
func TestLookupRefusesBeforeAskingGitHub(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"actions/checkout", "v7"},
		{"actions/checkout", "v7", "action.yml", "extra"},
		{"eversport/ai-platform", "v1", "README.md"},
		{"actions-evil/checkout", "v7", "action.yml"},
		{"evil/actions/checkout", "v7", "action.yml"},
		{"actions/checkout/../../evil/x", "v7", "action.yml"},
		{"actions/..", "v7", "action.yml"},
		{"actions/checkout", "v7", "../../../user"},
		{"actions/checkout", "v7", "a/../../b"},
		{"actions/checkout", "v7", "action.yml?ref=main"},
		{"actions/checkout", "v7", "a%2e%2e/b"},
		{"actions/checkout", "v7", "/action.yml"},
		{"actions/checkout", "../heads/main", "action.yml"},
		{"actions/checkout", "v7&x=1", "action.yml"},
		{"actions/checkout", "", "action.yml"},
		{"actions/checkout", "-X", "action.yml"},
		{"actions/checkout", "v7", "--method"},
		{"actions/checkout\n", "v7", "action.yml"},
	} {
		gh := func(a ...string) (string, error) {
			t.Errorf("%q reached GitHub as %q", args, a)
			return "", nil
		}
		var out, errb strings.Builder
		if code := runLookup(args, gh, &out, &errb); code != 2 || out.Len() != 0 {
			t.Errorf("%q: exit %d, printed %q", args, code, out.String())
		}
	}
}

func TestLookupSaysWhatItCouldNotRead(t *testing.T) {
	for name, gh := range map[string]Gh{
		"no such tag": func(...string) (string, error) { return "", errors.New("HTTP 404") },
		"a directory": func(...string) (string, error) { return `[{"type":"file"}]`, nil },
		"a submodule": func(...string) (string, error) { return `{"type":"submodule"}`, nil },
		"over 1 MB":   func(...string) (string, error) { return `{"type":"file","encoding":"none","content":""}`, nil },
		"bad base64":  func(...string) (string, error) { return `{"type":"file","encoding":"base64","content":"%"}`, nil },
	} {
		var out, errb strings.Builder
		if code := runLookup([]string{"actions/checkout", "v7", "action.yml"}, gh, &out, &errb); code != 1 || out.Len() != 0 || errb.Len() == 0 {
			t.Errorf("%s: exit %d, printed %q, said %q", name, code, out.String(), errb.String())
		}
	}
}
