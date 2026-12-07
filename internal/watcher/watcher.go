package watcher

import (
	"log"
	"path/filepath"
	"sort"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/fsnotify/fsnotify"

	"github.com/paradise-runner/toast/internal/messages"
)

// dirDebounce coalesces bursts of create/remove/rename events (a git checkout,
// a build writing many files) into one DirsChangedOnDiskMsg.
const dirDebounce = 100 * time.Millisecond

// Watcher wraps fsnotify. Watches are reference-counted per path because the
// editor (directory of each open file) and the sidebar (each loaded directory)
// watch the same directories independently.
type Watcher struct {
	w    *fsnotify.Watcher
	send func(tea.Msg)

	mu     sync.Mutex
	counts map[string]int
}

func New(send func(tea.Msg)) (*Watcher, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	watcher := &Watcher{w: w, send: send, counts: make(map[string]int)}
	go watcher.loop()
	return watcher, nil
}

// Watch adds one reference to path, starting the OS watch on the first.
func (wt *Watcher) Watch(path string) error {
	wt.mu.Lock()
	defer wt.mu.Unlock()
	if wt.counts[path] == 0 {
		if err := wt.w.Add(path); err != nil {
			return err
		}
	}
	wt.counts[path]++
	return nil
}

// Unwatch drops one reference to path, stopping the OS watch on the last.
func (wt *Watcher) Unwatch(path string) error {
	wt.mu.Lock()
	defer wt.mu.Unlock()
	n := wt.counts[path]
	if n == 0 {
		return nil
	}
	if n > 1 {
		wt.counts[path] = n - 1
		return nil
	}
	delete(wt.counts, path)
	return wt.w.Remove(path)
}

func (wt *Watcher) Close() { wt.w.Close() }

func (wt *Watcher) loop() {
	pending := make(map[string]struct{})
	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case event, ok := <-wt.w.Events:
			if !ok {
				return
			}
			if event.Has(fsnotify.Write) || event.Has(fsnotify.Create) || event.Has(fsnotify.Remove) {
				wt.send(messages.FileChangedOnDiskMsg{Path: event.Name})
			}
			if event.Has(fsnotify.Create) || event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
				pending[filepath.Dir(event.Name)] = struct{}{}
				if timer == nil {
					timer = time.NewTimer(dirDebounce)
					timerC = timer.C
				}
			}
		case <-timerC:
			dirs := make([]string, 0, len(pending))
			for d := range pending {
				dirs = append(dirs, d)
			}
			sort.Strings(dirs)
			clear(pending)
			timer, timerC = nil, nil
			wt.send(messages.DirsChangedOnDiskMsg{Dirs: dirs})
		case err, ok := <-wt.w.Errors:
			if !ok {
				return
			}
			log.Printf("watcher error: %v", err)
		}
	}
}
