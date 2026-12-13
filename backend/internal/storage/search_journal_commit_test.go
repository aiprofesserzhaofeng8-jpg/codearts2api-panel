package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

var errInjectedSearch = errors.New("injected search disk failure")

type faultSearchFile struct {
	*os.File
	point string
	syncs int
}

func (f *faultSearchFile) WriteAt(p []byte, off int64) (int, error) {
	if f.point == "short_write" {
		return f.File.WriteAt(p[:len(p)/2], off)
	}
	return f.File.WriteAt(p, off)
}
func (f *faultSearchFile) Sync() error {
	f.syncs++
	if err := f.File.Sync(); err != nil {
		return err
	}
	if f.syncs == 1 {
		switch f.point {
		case "sync_error", "undo_truncate", "undo_sync":
			return errInjectedSearch
		case "synced_crash":
			panic(errInjectedSearch)
		}
	}
	if f.syncs == 2 && f.point == "undo_sync" {
		return errInjectedSearch
	}
	return nil
}
func (f *faultSearchFile) Truncate(size int64) error {
	if f.point == "undo_truncate" {
		return errInjectedSearch
	}
	return f.File.Truncate(size)
}

func searchCommitFixture(t *testing.T, quota int64) (*Store, string) {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	s.st.ExternalSearch.Services = []SearchService{{ID: "s", Name: "fixture", Quota: quota, Provider: "exa"}}
	if err = s.Save(); err != nil {
		t.Fatal(err)
	}
	return s, "s"
}

// Windows append-only handles lack the write permission needed by Truncate.
// Exercise rollback on the very handle used to write a complete journal line.
func TestSearchAppendHandleCanRollback(t *testing.T) {
	s, id := searchCommitFixture(t, 10)
	path := searchJournalPath(s.path)
	before := readSearchFile(t, path)
	size := int64(len(before))
	f, err := openSearchAppendFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()

	line, err := encodeSearchLine(searchJournalRecord{searchJournalFormat, s.st.SearchInstance, 1, id, "reserve", searchCount{}, searchCount{"2026-12", 1}})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := f.WriteAt(line, size); err != nil || n != len(line) {
		t.Fatalf("write at %d: wrote %d/%d bytes, err=%v", size, n, len(line), err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if got := readSearchFile(t, path); got != before {
		t.Fatalf("rollback did not restore original journal (got %d bytes, want %d)", len(got), size)
	}
}

func TestSearchCommitFaults(t *testing.T) {
	for _, op := range []string{"reserve", "refund"} {
		for _, point := range []string{"before_append", "short_write", "sync_error", "synced_crash", "undo_truncate", "undo_sync"} {
			t.Run(op+"/"+point, func(t *testing.T) {
				s, id := searchCommitFixture(t, 10)
				// One confirmed append beyond the disk checkpoint.
				v, _, err := s.ReserveSearchAttempt("", id, nil, true)
				if err != nil {
					t.Fatal(err)
				}
				before := readSearchFile(t, s.path)
				s.searchOpen = func(path string) (searchAppendFile, error) {
					if point == "before_append" {
						return nil, errInjectedSearch
					}
					f, err := openSearchAppendFile(path)
					return &faultSearchFile{File: f, point: point}, err
				}
				outbound := 0
				func() {
					defer func() {
						if r := recover(); r != nil {
							if point != "synced_crash" || r != errInjectedSearch {
								panic(r)
							}
							err = errInjectedSearch
						}
					}()
					if op == "reserve" {
						_, _, err = s.ReserveSearchAttempt("", id, nil, true)
						if err == nil {
							outbound++
						}
					} else {
						err = s.CancelSearchAttempt(v, false)
					}
				}()
				if outbound != 0 || point != "synced_crash" && !errors.Is(err, ErrUsagePersistence) || s.st.ExternalSearch.Services[0].Used != 1 || *s.st.SearchSequence != 1 {
					t.Fatal("published unconfirmed change", err)
				}
				if point == "undo_truncate" || point == "undo_sync" {
					if err = s.Save(); err != nil {
						t.Fatal(err)
					}
					if readSearchFile(t, s.path) != before {
						t.Fatal("advanced frozen checkpoint")
					}
					if _, _, err = s.ReserveSearchAttempt("", id, nil, true); !errors.Is(err, ErrUsagePersistence) {
						t.Fatal(err)
					}
					if err = s.CancelSearchAttempt(v, false); !errors.Is(err, ErrUsagePersistence) {
						t.Fatal(err)
					}
					if err = s.DeleteSearchService(id, s.SearchCatalog().Revision); !errors.Is(err, ErrUsagePersistence) {
						t.Fatal(err)
					}
				}
				s, err = Open(s.path)
				if err != nil {
					t.Fatal(err)
				}
				want := int64(1)
				if point == "synced_crash" || point == "undo_truncate" {
					if op == "reserve" {
						want++
					} else {
						want--
					}
				}
				if got := s.SearchCatalog().Services[0].Used; got != want {
					t.Fatalf("restart got %d want %d", got, want)
				}
			})
		}
	}
}
func TestSearchLastSlotJournal(t *testing.T) {
	s, id := searchCommitFixture(t, 1)
	var outbound atomic.Int32
	done := make(chan struct{}, 2)
	for range 2 {
		go func() {
			if _, _, err := s.ReserveSearchAttempt("", id, nil, true); err == nil {
				outbound.Add(1)
			}
			done <- struct{}{}
		}()
	}
	<-done
	<-done
	if outbound.Load() != 1 || strings.Count(readSearchFile(t, searchJournalPath(s.path)), `"op":"reserve"`) != 1 {
		t.Fatal("last slot not committed exactly once")
	}
}
func TestSearchJournalConfigurationChanges(t *testing.T) {
	s, id := searchCommitFixture(t, 10)
	s.st.ExternalSearch.Services[0].Month = "2000-01"
	s.st.ExternalSearch.Services[0].Used = 90
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	v, _, err := s.ReserveSearchAttempt("", id, nil, true)
	if err != nil || v.Used != 1 {
		t.Fatal(v.Used, err)
	}
	quota := int64(0)
	on := true
	key := "fixture-key"
	if _, err = s.SaveSearchService(id, SearchServicePatch{Quota: &quota, Enabled: &on, APIKey: &key}, s.SearchCatalog().Revision); err != nil {
		t.Fatal(err)
	}
	raw := readSearchFile(t, searchJournalPath(s.path))
	if _, _, err = s.ReserveSearchAttempt("", id, nil, true); err != nil || raw != readSearchFile(t, searchJournalPath(s.path)) {
		t.Fatal("unlimited attempt wrote journal", err)
	}
	on = false
	if _, err = s.SaveSearchService(id, SearchServicePatch{Enabled: &on}, s.SearchCatalog().Revision); err != nil {
		t.Fatal(err)
	}
	if err = s.DeleteSearchService(id, s.SearchCatalog().Revision); err != nil {
		t.Fatal(err)
	}
	name, provider := "fixture", "exa"
	newID, err := s.SaveSearchService("", SearchServicePatch{Name: &name, Provider: &provider}, s.SearchCatalog().Revision)
	if err != nil || newID == id {
		t.Fatal("service ID reused", err)
	}
	if err = s.CancelSearchAttempt(v, false); err != nil {
		t.Fatal(err)
	}
	s, err = Open(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if *s.st.SearchSequence != 1 || s.SearchCatalog().Services[0].Used != 0 || s.SearchCatalog().Services[0].ID != newID {
		t.Fatal("revived deleted service")
	}
}

type pausedSearchFile struct {
	*os.File
	written, resume chan struct{}
}

func (f *pausedSearchFile) Sync() error {
	close(f.written)
	<-f.resume
	return f.File.Sync()
}
func TestSearchCheckpointWaitsForCommit(t *testing.T) {
	s, id := searchCommitFixture(t, 5)
	written, resume := make(chan struct{}), make(chan struct{})
	s.searchOpen = func(path string) (searchAppendFile, error) {
		f, err := openSearchAppendFile(path)
		return &pausedSearchFile{f, written, resume}, err
	}
	appendDone, saveDone := make(chan error, 1), make(chan error, 1)
	go func() { _, _, err := s.ReserveSearchAttempt("", id, nil, true); appendDone <- err }()
	<-written
	go func() { saveDone <- s.Save() }()
	if s.saveMu.TryLock() {
		s.saveMu.Unlock()
		t.Fatal("snapshot could pass pending fsync")
	}
	close(resume)
	if err := <-appendDone; err != nil {
		t.Fatal(err)
	}
	if err := <-saveDone; err != nil {
		t.Fatal(err)
	}
	raw := readSearchFile(t, searchJournalPath(s.path))
	h, err := decodeSearchHeader([]byte(raw))
	if err != nil || h.Base != 1 || h.Instance != s.st.SearchInstance {
		t.Fatal("rotation omitted checkpoint", h, err)
	}
	s.searchOpen = nil
	if _, _, err = s.ReserveSearchAttempt("", id, nil, true); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		s, err = Open(s.path)
		if err != nil {
			t.Fatal(err)
		}
		if *s.st.SearchSequence != 2 || s.SearchCatalog().Services[0].Used != 2 {
			t.Fatal("lost suffix")
		}
	}
}
