package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/chelmertz/dotfiles/claude-review/ids"
)

// The session index used to re-read every transcript on every tick: 957
// files, 2.7G, every five minutes, for most of a tick's CPU and its 1G memory
// peaks. Transcripts are append-only, so IndexSessionsCached remembers how far
// it read each one and reads only what was appended since. A file that shrank
// or was replaced (another inode) is read again from the start, and a file
// that is gone takes its hits with it.
//
// The hits are stored after skip, so the cache is only valid for one skip
// function; tick's (isRoundSession) depends on nothing but its arguments.

type cachedTranscript struct {
	Inode  uint64               `json:"inode"`
	Offset int64                `json:"offset"`
	Hits   map[string]cachedHit `json:"hits"`
}

type cachedHit struct {
	ID string    `json:"id"`
	At time.Time `json:"at"`
}

type sessionCache struct {
	Files map[string]cachedTranscript `json:"files"`
}

// IndexSessionsCached is IndexSessions reading only what each transcript
// gained since the last call, with its progress kept in cachePath.
func IndexSessionsCached(claudeDir, cachePath string, skip func(prURL string, id ids.SessionID) bool) (map[string]SessionHit, error) {
	files, err := filepath.Glob(filepath.Join(claudeDir, "projects", "*", "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var cache sessionCache
	if b, err := os.ReadFile(cachePath); err == nil { //nolint:gosec // our own state file
		_ = json.Unmarshal(b, &cache) // a corrupt cache is an empty one
	}
	next := sessionCache{Files: map[string]cachedTranscript{}}
	var errs []string
	for _, f := range files {
		ct, err := advance(f, cache.Files[f], skip)
		if err != nil {
			errs = append(errs, filepath.Base(f))
		}
		next.Files[f] = ct
	}
	if err := writeAtomic(cachePath, next); err != nil {
		errs = append(errs, "cache: "+err.Error())
	}
	hits := map[string]SessionHit{}
	for _, ct := range next.Files {
		for pr, h := range ct.Hits {
			id, err := ids.ParseSession(h.ID)
			if err != nil {
				continue
			}
			if cur, ok := hits[pr]; !ok || h.At.After(cur.At) {
				hits[pr] = SessionHit{ID: id, At: h.At}
			}
		}
	}
	if len(errs) > 0 {
		return hits, fmt.Errorf("could not read %d transcripts: %s", len(errs), strings.Join(errs, ", "))
	}
	return hits, nil
}

// indexLines indexes each complete line of r into found and returns the bytes
// those lines span, up to the first read error other than the end of r.
func indexLines(r io.Reader, skip func(prURL string, id ids.SessionID) bool, found map[string]SessionHit) (int64, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	var n int64
	for {
		line, err := br.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		n += int64(len(line))
		if worthDecoding(line) {
			indexLine(line, skip, found)
		}
	}
}

// advance reads path from where ct stopped, or from the start when the file
// is not the one ct describes, and returns the updated entry. Only complete
// lines move the offset: the last one may be mid-write.
func advance(path string, ct cachedTranscript, skip func(prURL string, id ids.SessionID) bool) (cachedTranscript, error) {
	f, err := os.Open(path) //nolint:gosec // a transcript under the user's own Claude dir
	if err != nil {
		return ct, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return ct, err
	}
	var ino uint64
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		ino = uint64(st.Ino) //nolint:unconvert // Ino's type differs by platform
	}
	if ct.Inode != ino || info.Size() < ct.Offset || ct.Hits == nil {
		ct = cachedTranscript{Inode: ino, Hits: map[string]cachedHit{}}
	}
	if info.Size() == ct.Offset {
		return ct, nil
	}
	if _, err := f.Seek(ct.Offset, io.SeekStart); err != nil {
		return ct, err
	}
	found := map[string]SessionHit{}
	for pr, h := range ct.Hits {
		if id, err := ids.ParseSession(h.ID); err == nil {
			found[pr] = SessionHit{ID: id, At: h.At}
		}
	}
	n, err := indexLines(f, skip, found)
	ct.Offset += n
	if err != nil {
		return ct, err
	}
	for pr, h := range found {
		ct.Hits[pr] = cachedHit{ID: h.ID.String(), At: h.At}
	}
	return ct, nil
}

func writeAtomic(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
