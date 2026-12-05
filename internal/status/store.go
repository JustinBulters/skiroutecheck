package status

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/JustinBulters/skiroutecheck/internal/scrape"
)

// ResortInfo is the fetch bookkeeping for one resort.
type ResortInfo struct {
	LastTry time.Time `json:"last_try"`
	Failed  bool      `json:"failed"` // last attempt failed
}

// Store keeps the latest snapshot per resort and persists it to disk.
type Store struct {
	mu    sync.RWMutex
	path  string
	snaps map[string]scrape.Snapshot
	info  map[string]ResortInfo
	next  time.Time
}

type diskState struct {
	Snapshots map[string]scrape.Snapshot `json:"snapshots"`
	Info      map[string]ResortInfo      `json:"info"`
}

// NewStore creates a store persisted at path ("" = memory only).
func NewStore(path string) *Store {
	return &Store{path: path, snaps: map[string]scrape.Snapshot{}, info: map[string]ResortInfo{}}
}

// Load reads the persisted state, if any.
func (s *Store) Load() error {
	if s.path == "" {
		return nil
	}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var d diskState
	if err := json.Unmarshal(b, &d); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.Snapshots != nil {
		s.snaps = d.Snapshots
	}
	if d.Info != nil {
		s.info = d.Info
	}
	return nil
}

func (s *Store) save() error {
	if s.path == "" {
		return nil
	}
	s.mu.RLock()
	b, err := json.Marshal(diskState{Snapshots: s.snaps, Info: s.info})
	s.mu.RUnlock()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".cache-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

// Put stores a snapshot directly (demo mode and tests).
func (s *Store) Put(snap scrape.Snapshot) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snaps[snap.Resort] = snap
	s.info[snap.Resort] = ResortInfo{LastTry: snap.Fetched}
}

// Snapshot returns the latest snapshot of resort, or nil.
func (s *Store) Snapshot(resort string) *scrape.Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if sn, ok := s.snaps[resort]; ok {
		return &sn
	}
	return nil
}

// Info returns the fetch bookkeeping of resort.
func (s *Store) Info(resort string) ResortInfo {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.info[resort]
}

// Next returns the time of the next scheduled fetch.
func (s *Store) Next() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.next
}

// Season is the yearly window in which we fetch ("MM-DD" bounds, inclusive).
type Season struct {
	StartMonth, StartDay int
	EndMonth, EndDay     int
}

// DefaultSeason runs from 20 November to 30 April.
var DefaultSeason = Season{11, 20, 4, 30}

// In reports whether t (local resort time) is inside the season.
func (se Season) In(t time.Time) bool {
	md := int(t.Month())*100 + t.Day()
	start := se.StartMonth*100 + se.StartDay
	end := se.EndMonth*100 + se.EndDay
	if start <= end {
		return md >= start && md <= end
	}
	return md >= start || md <= end // wraps over new year
}

// Scheduler fetches all resorts at a fixed interval.
type Scheduler struct {
	Store    *Store
	Scrapers []scrape.Scraper
	Client   *scrape.Client
	Interval time.Duration
	Season   Season
	Loc      *time.Location
	Log      *slog.Logger
}

// Run blocks until ctx is cancelled.
func (sc *Scheduler) Run(ctx context.Context) {
	for {
		now := time.Now()
		if sc.Season.In(now.In(sc.Loc)) {
			sc.fetchAll(ctx)
		} else {
			sc.Log.Info("off-season, skipping fetch")
		}
		next := now.Add(sc.Interval)
		sc.Store.mu.Lock()
		sc.Store.next = next
		sc.Store.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
	}
}

func (sc *Scheduler) fetchAll(ctx context.Context) {
	for _, s := range sc.Scrapers {
		fctx, cancel := context.WithTimeout(ctx, 90*time.Second)
		snap, err := s.Fetch(fctx, sc.Client)
		cancel()
		id := s.Resort()
		sc.Store.mu.Lock()
		inf := ResortInfo{LastTry: time.Now().UTC(), Failed: err != nil}
		sc.Store.info[id] = inf
		if err == nil {
			snap.Resort = id
			sc.Store.snaps[id] = snap
		}
		sc.Store.mu.Unlock()
		if err != nil {
			// Details stay in the container log only.
			sc.Log.Warn("fetch failed", "resort", id, "err", err)
		} else {
			sc.Log.Info("fetched", "resort", id, "facilities", len(snap.Facilities))
		}
		if ctx.Err() != nil {
			return
		}
	}
	if err := sc.Store.save(); err != nil {
		sc.Log.Warn("saving cache failed", "err", err)
	}
}
