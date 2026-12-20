package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"sync"
	"time"
)

// Release notes, for the title bar's "What's new" popup.
//
// Kept apart from Status on purpose. Status is polled once a second while an
// apply runs and rides along on /api/version; a page of release bodies on every
// one of those would be tens of KB of markdown nobody is reading. Notes are
// fetched only when someone opens the popup, and cached briefly so reopening it
// does not spend another call against GitHub's 60/hour unauthenticated limit.
//
// The list is every STABLE release, not just the latest: a user two releases
// behind who is shown only the newest notes is told the update is a small patch
// when it is not. The client picks the window it wants (newer than running, for
// the pre-install view; between the last-seen and running versions, for the
// post-update chip), so one endpoint serves both.

const (
	notesTTL      = 10 * time.Minute
	notesPerPage  = 30
	notesBodySize = 4 << 20
)

// Note is one release's notes. Body is the release's markdown as published.
type Note struct {
	Version   string    `json:"version"`
	Name      string    `json:"name"`
	Published time.Time `json:"published_at"`
	Body      string    `json:"body"`
	URL       string    `json:"html_url"`
}

type notesCache struct {
	mu    sync.Mutex
	at    time.Time
	notes []Note
}

type ghReleaseNotes struct {
	TagName    string    `json:"tag_name"`
	Name       string    `json:"name"`
	Body       string    `json:"body"`
	HTMLURL    string    `json:"html_url"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Published  time.Time `json:"published_at"`
}

// Notes returns the stable releases' notes, newest version first. It does not
// depend on Enabled: reading what a release changed is harmless on any build,
// and a dev build simply has no version for the client to compare against.
func (c *Checker) Notes(ctx context.Context) ([]Note, error) {
	c.notes.mu.Lock()
	defer c.notes.mu.Unlock()
	if c.notes.notes != nil && time.Since(c.notes.at) < notesTTL {
		return c.notes.notes, nil
	}
	notes, err := c.fetchNotes(ctx)
	if err != nil {
		// A stale list beats an error popup; GitHub being briefly unreachable
		// does not make last time's notes wrong.
		if c.notes.notes != nil {
			return c.notes.notes, nil
		}
		return nil, err
	}
	c.notes.notes, c.notes.at = notes, time.Now()
	return notes, nil
}

func (c *Checker) fetchNotes(ctx context.Context) ([]Note, error) {
	api := fmt.Sprintf("https://api.github.com/repos/%s/releases?per_page=%d", c.repo, notesPerPage)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github api: %s", resp.Status)
	}
	var rels []ghReleaseNotes
	if err := json.NewDecoder(io.LimitReader(resp.Body, notesBodySize)).Decode(&rels); err != nil {
		return nil, err
	}
	return stableNotes(rels), nil
}

// stableNotes drops drafts, prereleases and anything whose tag is not plain
// semver (an -rcN tag fails parseSemver), then sorts newest version first.
// Sorted by version rather than by publish date: a hotfix cut on an older line
// must not sit above the release it is older than.
func stableNotes(rels []ghReleaseNotes) []Note {
	out := make([]Note, 0, len(rels))
	for _, r := range rels {
		if r.Draft || r.Prerelease {
			continue
		}
		if _, ok := parseSemver(r.TagName); !ok {
			continue
		}
		out = append(out, Note{Version: r.TagName, Name: r.Name, Published: r.Published, Body: r.Body, URL: r.HTMLURL})
	}
	sort.SliceStable(out, func(i, j int) bool { return newer(out[j].Version, out[i].Version) })
	return out
}
