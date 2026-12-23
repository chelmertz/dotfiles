package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const lookupUsage = "usage: claude-review lookup <actions|github>/<repo> <tag> <path>"

// lookupRule allows a round the one read outside its PR's repository. The
// command itself bounds what it reads, so the rule names no repository.
const lookupRule = "Bash(claude-review lookup *)"

var (
	// The owners are GitHub's own, whose repositories are public: nothing a
	// round reads here is news to whoever can read its PR.
	lookupRepo = regexp.MustCompile(`^(?:actions|github)/[A-Za-z0-9_.-]+$`)
	// A tag or a path: plain characters only, so neither can add a query to
	// the URL or read as a flag.
	lookupPlain = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.-]*(?:/[A-Za-z0-9_.][A-Za-z0-9_.-]*)*$`)
)

// lookupURL is the GitHub API path for one file. The ref is always spelled
// refs/tags/: only the repository's owner makes a tag there, while a commit
// pushed to anyone's fork answers under the parent's name, so a bare sha
// would show an outsider's file as the owner's.
func lookupURL(repo, tag, path string) (string, error) {
	if !lookupRepo.MatchString(repo) {
		return "", errors.New("only public repositories of `actions` and `github` can be read")
	}
	if !lookupPlain.MatchString(tag) {
		return "", errors.New("not a tag name")
	}
	if !lookupPlain.MatchString(path) {
		return "", errors.New("not a file path")
	}
	for _, s := range strings.Split(repo+"/"+tag+"/"+path, "/") {
		if strings.Trim(s, ".") == "" {
			return "", errors.New("a segment of only dots is refused")
		}
	}
	return "repos/" + repo + "/contents/" + path + "?ref=refs/tags/" + tag, nil
}

// runLookup is `claude-review lookup <repo> <tag> <path>`: one file of a
// GitHub-owned action at a release tag, for a fact a review depends on.
func runLookup(args []string, gh Gh, stdout, stderr io.Writer) int {
	if len(args) != 3 {
		fmt.Fprintln(stderr, lookupUsage)
		return 2
	}
	url, err := lookupURL(args[0], args[1], args[2])
	if err != nil {
		fmt.Fprintf(stderr, "claude-review lookup: %v\n%s\n", err, lookupUsage)
		return 2
	}
	out, err := gh(ghAPI, url)
	if err != nil {
		return readFail("lookup", fmt.Errorf("no such file at tag %s, or GitHub did not answer: %w", args[1], err), stderr)
	}
	// A directory answers with a list, which does not parse as a file.
	var f struct{ Type, Encoding, Content string }
	if err := json.Unmarshal([]byte(out), &f); err != nil || f.Type != "file" || f.Encoding != "base64" {
		return readFail("lookup", errors.New("not a file GitHub returns whole"), stderr)
	}
	text, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(f.Content, "\n", ""))
	if err != nil {
		return readFail("lookup", err, stderr)
	}
	fmt.Fprintf(stdout, "%s at tag %s, %s\n\n%s", args[0], args[1], args[2], text)
	return 0
}
