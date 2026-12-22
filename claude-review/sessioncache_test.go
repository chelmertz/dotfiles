package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIndexSessionsCachedReadsOnlyWhatWasAppended(t *testing.T) {
	const (
		pr     = "https://github.com/acme/widgets/pull/42"
		pr2    = "https://github.com/acme/widgets/pull/43"
		pr3    = "https://github.com/acme/widgets/pull/44"
		review = "22222222-2222-2222-2222-222222222222"
		later  = "44444444-4444-4444-4444-444444444444"
	)
	dir := t.TempDir()
	cache := filepath.Join(t.TempDir(), "session-index.json")
	a := filepath.Join(dir, "projects", "-b", review+".jsonl")
	b := filepath.Join(dir, "projects", "-c", later+".jsonl")
	first := transcriptLine(t, bashCall(review, "2026-11-02T10:00:00Z", "gh pr review "+pr+" --comment -b ok"))
	half := transcriptLine(t, bashCall(review, "2026-11-03T10:00:00Z", "gh pr review "+pr2+" -c -b y"))
	writeTranscript(t, a, first, strings.TrimSuffix(half, "\n")) // last line mid-write
	writeTranscript(t, b, transcriptLine(t, bashCall(later, "2026-11-01T10:00:00Z", "gh pr review "+pr+" -c -b old")))

	got, err := IndexSessionsCached(dir, cache, isRoundSession)
	if err != nil {
		t.Fatal(err)
	}
	want, err := IndexSessions(dir, isRoundSession)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) || got[pr] != want[pr] {
		t.Fatalf("first pass differs from a full scan:\ncached %+v\nfull   %+v", got, want)
	}
	if _, ok := got[pr2]; ok {
		t.Fatal("a half-written line counted")
	}

	// Blank out what was already read, keeping size and inode, then append.
	// A re-read would lose the review session's hit; a cached read keeps it.
	f, err := os.OpenFile(a, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte(strings.Repeat(" ", len(first)-1)), 0); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	f, err = os.OpenFile(a, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\n" + transcriptLine(t, bashCall(review, "2026-11-04T10:00:00Z", "gh pr review "+pr3+" -c -b again"))); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	got, err = IndexSessionsCached(dir, cache, isRoundSession)
	if err != nil {
		t.Fatal(err)
	}
	if h := got[pr]; h.ID != mustSession(review) || !h.At.Equal(time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("the already-read line was read again: %+v", got)
	}
	if h := got[pr3]; h.ID != mustSession(review) {
		t.Errorf("appended line missed: %+v", got)
	}
	if h := got[pr2]; h.ID != mustSession(review) {
		t.Errorf("the line completed since the last pass was missed: %+v", got)
	}

	// A replaced file (new inode) is read from the start; a deleted one
	// takes its hits with it.
	tmp := a + ".new"
	writeTranscript(t, tmp, transcriptLine(t, bashCall(review, "2026-11-05T10:00:00Z", "gh pr view "+pr)))
	if err := os.Rename(tmp, a); err != nil {
		t.Fatal(err)
	}
	got, _ = IndexSessionsCached(dir, cache, isRoundSession)
	if h := got[pr]; h.ID != mustSession(later) {
		t.Errorf("a replaced transcript kept its old hits: %+v", got)
	}
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	got, _ = IndexSessionsCached(dir, cache, isRoundSession)
	if len(got) != 0 {
		t.Errorf("hits outlived their transcripts: %+v", got)
	}
}

// A transcript that gained nothing is not read again, a line appended out
// of order does not displace a later cached hit, and a cache that cannot
// be written still answers, with the failure said.
func TestIndexSessionsCachedKeepsWhatItRead(t *testing.T) {
	const (
		pr     = "https://github.com/acme/widgets/pull/42"
		review = "22222222-2222-2222-2222-222222222222"
	)
	dir := t.TempDir()
	cache := filepath.Join(t.TempDir(), "session-index.json")
	a := filepath.Join(dir, "projects", "-b", review+".jsonl")
	first := transcriptLine(t, bashCall(review, "2026-11-05T10:00:00Z", "gh pr review "+pr+" -c -b ok"))
	writeTranscript(t, a, first)
	at := time.Date(2026, 11, 5, 10, 0, 0, 0, time.UTC)
	if got, err := IndexSessionsCached(dir, cache, isRoundSession); err != nil || !got[pr].At.Equal(at) {
		t.Fatalf("first pass %+v, %v", got, err)
	}

	// Same size, same inode, content blanked: only a re-read would notice.
	blank := strings.Repeat(" ", len(first)-1) + "\n"
	if err := os.WriteFile(a, []byte(blank), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := IndexSessionsCached(dir, cache, isRoundSession); err != nil || !got[pr].At.Equal(at) {
		t.Errorf("an unchanged size was read again: %+v, %v", got, err)
	}

	f, err := os.OpenFile(a, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(transcriptLine(t, bashCall(review, "2026-11-04T10:00:00Z", "gh pr review "+pr+" -c -b older"))); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if got, err := IndexSessionsCached(dir, cache, isRoundSession); err != nil || !got[pr].At.Equal(at) {
		t.Errorf("an older appended line displaced the cached hit: %+v, %v", got, err)
	}

	got, err := IndexSessionsCached(dir, filepath.Join(dir, "missing", "session-index.json"), isRoundSession)
	if err == nil || !strings.Contains(err.Error(), "cache: ") || got[pr].ID != mustSession(review) {
		t.Errorf("an unwritable cache: %+v, %v", got, err)
	}
}
