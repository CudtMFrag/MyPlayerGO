package scrape

import (
	"context"
	"errors"
	"strings"
	"time"
)

// The scraping queue: cards ask for their files as they appear, folders
// are scraped on demand, and re-scraping forces a fresh match. A few
// workers run the jobs; Status tells how far a batch got.

// Job is one file to match. Force re-matches a cached file (re-scraping).
type Job struct {
	Key   string `json:"key"`
	Name  string `json:"name"`
	Force bool   `json:"force"`
}

// Status is the queue's progress since it last went idle.
type Status struct {
	Running   bool   `json:"running"`
	Total     int    `json:"total"`
	Done      int    `json:"done"`
	Matched   int    `json:"matched"`
	Unmatched int    `json:"unmatched"`
	Failed    int    `json:"failed"`
	Current   string `json:"current"`             // file name being matched ("" when idle)
	LastError string `json:"lastError,omitempty"` // the last source error, for the settings page
	// Retryable counts the failed files (a source error, not "no match")
	// that RetryFailed can queue again.
	Retryable int `json:"retryable"`
}

const (
	queueWorkers = 2
	statusEvery  = 150 * time.Millisecond
)

type queued struct {
	Job
	gen    int
	since  time.Time // when a forced job was queued
	cancel context.CancelFunc
}

type queueState struct {
	jobs     []*queued
	pending  map[string]*queued // queued, not yet running
	active   map[string]*queued
	gen      int
	workers  int
	st       Status
	current  []string // names of running jobs, oldest first
	failed   []Job    // jobs that ended in a source error, for RetryFailed
	notified bool     // a status callback is scheduled
}

// Enqueue matches key in the background unless it is cached, queued or running.
func (sc *Scraper) Enqueue(key, fileName string) {
	sc.Add([]Job{{Key: key, Name: fileName}})
}

// Add queues jobs and returns how many were queued. Without Force, files
// already matched (or queued) are skipped; with Force a queued job is
// upgraded and a running one queued again.
func (sc *Scraper) Add(jobs []Job) int {
	if !sc.Usable() && sc.Locate == nil {
		return 0
	}
	now := sc.now()
	sc.mu.Lock()
	defer sc.mu.Unlock()
	q := &sc.q
	if len(q.jobs) == 0 && len(q.active) == 0 {
		q.st = Status{}
		q.failed = nil
	}
	n := 0
	for _, j := range jobs {
		if j.Key == "" {
			continue
		}
		if p, ok := q.pending[j.Key]; ok {
			if j.Force && !p.Force {
				p.Force, p.since = true, now
			}
			continue
		}
		if _, running := q.active[j.Key]; running && !j.Force {
			continue
		}
		if _, cached := sc.store.Get(j.Key); cached && !j.Force {
			continue
		}
		it := &queued{Job: j, gen: q.gen, since: now}
		q.pending[j.Key] = it
		q.jobs = append(q.jobs, it)
		q.st.Total++
		n++
	}
	if n == 0 {
		return 0
	}
	q.st.Running = true
	for q.workers < queueWorkers {
		q.workers++
		go sc.worker()
	}
	sc.cond.Broadcast()
	sc.notifyLocked()
	return n
}

// Stop drops the queued jobs and cancels the running ones.
func (sc *Scraper) Stop() {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	q := &sc.q
	q.gen++
	q.jobs = nil
	clear(q.pending)
	for _, it := range q.active {
		if it.cancel != nil {
			it.cancel()
		}
	}
	q.st.Total = q.st.Done
	q.st.Running = false
	q.st.Current = ""
	sc.notifyLocked()
}

// Status reports the queue's progress.
func (sc *Scraper) Status() Status {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	return sc.statusLocked()
}

func (sc *Scraper) statusLocked() Status {
	st := sc.q.st
	if n := len(sc.q.current); n > 0 {
		st.Current = sc.q.current[n-1]
	} else {
		st.Current = ""
	}
	st.Running = len(sc.q.jobs) > 0 || len(sc.q.active) > 0
	st.Retryable = len(sc.q.failed)
	return st
}

// notifyLocked schedules one OnStatus call (status changes are coalesced).
func (sc *Scraper) notifyLocked() {
	if sc.OnStatus == nil || sc.q.notified {
		return
	}
	sc.q.notified = true
	time.AfterFunc(statusEvery, func() {
		sc.mu.Lock()
		sc.q.notified = false
		st := sc.statusLocked()
		fn := sc.OnStatus
		sc.mu.Unlock()
		if fn != nil {
			fn(st)
		}
	})
}

func (sc *Scraper) worker() {
	for {
		sc.mu.Lock()
		q := &sc.q
		for len(q.jobs) == 0 {
			sc.cond.Wait()
		}
		it := q.jobs[0]
		q.jobs = q.jobs[1:]
		delete(q.pending, it.Key)
		if prev, ok := q.active[it.Key]; ok && prev.cancel != nil {
			prev.cancel() // a forced job replaces a running one
		}
		ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
		if it.Force {
			ctx = context.WithValue(ctx, freshKey{}, it.since)
		}
		it.cancel = cancel
		q.active[it.Key] = it
		q.current = append(q.current, it.Name)
		sc.notifyLocked()
		sc.mu.Unlock()

		m, err := sc.auto(ctx, it.Key, it.Name, it.Force)
		cancel()

		sc.mu.Lock()
		if q.active[it.Key] == it {
			delete(q.active, it.Key)
		}
		for i, n := range q.current {
			if n == it.Name {
				q.current = append(q.current[:i], q.current[i+1:]...)
				break
			}
		}
		counted := it.gen == q.gen
		if counted {
			q.st.Done++
			switch {
			case err == nil:
				q.st.Matched++
			case errors.Is(err, ErrNoMatch):
				q.st.Unmatched++
			case errors.Is(err, context.Canceled):
				q.st.Done--
				q.st.Total--
			default:
				q.st.Failed++
				q.st.LastError = err.Error()
				q.failed = append(q.failed, Job{Key: it.Key, Name: it.Name, Force: true})
			}
		}
		sc.notifyLocked()
		sc.mu.Unlock()
		if err != nil {
			// Unmatched, but with a poster of its own.
			if p, ok := sc.Partial(it.Key); ok {
				m, err = p, nil
			}
		}
		if err == nil && counted && sc.OnUpdate != nil {
			sc.OnUpdate(it.Key, m)
		}
	}
}

// RetryFailed queues again the files whose matching failed on a source
// error (a timeout, a source that was down); it returns how many.
func (sc *Scraper) RetryFailed() int {
	sc.mu.Lock()
	jobs := sc.q.failed
	sc.q.failed = nil
	sc.q.st.Failed = 0
	sc.q.st.LastError = ""
	sc.notifyLocked()
	sc.mu.Unlock()
	return sc.Add(jobs)
}

// RescrapeAll re-matches every file known to the cache (matched or not),
// except those the user edited. It returns how many were queued.
func (sc *Scraper) RescrapeAll() int {
	keys := sc.store.Keys()
	jobs := make([]Job, 0, len(keys))
	for _, k := range keys {
		if m, ok := sc.store.Get(k); ok && m.Custom {
			continue
		}
		jobs = append(jobs, Job{Key: k, Name: nameOfKey(k), Force: true})
	}
	return sc.Add(jobs)
}

// nameOfKey is the file name in a "<server>|<path>" key.
func nameOfKey(key string) string {
	_, p, ok := strings.Cut(key, "|")
	if !ok {
		p = key
	}
	f, _ := splitPath(p)
	return f
}
