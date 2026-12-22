package main

import (
	"errors"
	"strings"
	"testing"
)

func TestGhIsRead(t *testing.T) {
	for _, c := range []struct {
		args []string
		read bool
	}{
		{[]string{"api", "repos/o/r/pulls/1"}, true},
		{[]string{"api", "--paginate", "repos/o/r/pulls/1/reviews"}, true},
		{[]string{"api", "user", "--jq", ".login"}, true},
		{[]string{"api", "graphql", "-f", "query=query($owner: String!) { x }", "-F", "owner=o"}, true},
		{[]string{"api", "graphql", "-f", "query={ viewer { login } }"}, true},
		{[]string{"api", "graphql", "-f", "query=mutation($id: ID!) { resolve }", "-f", "id=1"}, false},
		{[]string{"api", "graphql", "-f", "query=mutation { resolve }"}, false}, // the query is the flag's value, not what precedes it
		{[]string{"api", "graphql", "-f"}, true},                                // a flag with no value reads past nothing
		{[]string{"api", "-X", "POST", "repos/o/r/issues/1/comments", "-f", "body=x"}, false},
		{[]string{"api", "--method=PUT", "repos/o/r/x"}, false},
		{[]string{"api", "--method", "PATCH", "repos/o/r/x"}, false},
		{[]string{"api", "-XDELETE", "repos/o/r/x"}, false},
		{[]string{"api", "repos/o/r/x", "-F", "n=1"}, false},
		{[]string{"api", "repos/o/r/x", "--field", "n=1"}, false},
		{[]string{"api", "repos/o/r/x", "--raw-field", "s=x"}, false},
		{[]string{"api", "repos/o/r/pulls/1/requested_reviewers", "-f", "reviewers[]=me"}, false}, // fields make gh POST
		{[]string{"api", "repos/o/r/x", "--input", "body.json"}, false},
		{[]string{"pr", "review", "1"}, false},
		{nil, false},
	} {
		if got := ghIsRead(c.args); got != c.read {
			t.Errorf("%q: read=%v, want %v", c.args, got, c.read)
		}
	}
}

// One tick asked GitHub 25 times for 11 distinct reads. A repeated read is
// answered from memory; a write empties it, so a read after a post sees the
// post; a failed read is asked again.
func TestGhCounterAnswersRepeatedReadsOnce(t *testing.T) {
	var asked []string
	state := "v1"
	fail := false
	c := &ghCounter{gh: func(args ...string) (string, error) {
		asked = append(asked, strings.Join(args, " "))
		if fail {
			return "", errors.New("HTTP 502")
		}
		if args[1] == "-X" {
			state = "v2"
		}
		return state, nil
	}}
	pr := []string{"api", "repos/o/r/pulls/1"}
	for range 3 {
		if out, _ := c.run(pr...); out != "v1" {
			t.Fatalf("read %q", out)
		}
	}
	if len(asked) != 1 || c.calls != 1 {
		t.Fatalf("three identical reads asked %d times (calls %d)", len(asked), c.calls)
	}
	if _, err := c.run("api", "-X", "POST", "repos/o/r/issues/1/comments", "-f", "body=x"); err != nil {
		t.Fatal(err)
	}
	if out, _ := c.run(pr...); out != "v2" {
		t.Fatalf("read after a write came from memory: %q", out)
	}
	fail = true
	other := []string{"api", "repos/o/r/pulls/2"}
	_, _ = c.run(other...)
	fail = false
	if out, err := c.run(other...); err != nil || out != "v2" {
		t.Fatalf("a failed read was remembered: %q %v", out, err)
	}
	if len(asked) != 5 {
		t.Fatalf("asked %d times: %q", len(asked), asked)
	}
}
