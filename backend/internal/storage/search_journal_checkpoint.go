package storage

import (
	"errors"
	"os"
	"path/filepath"
)

// Save holds saveMu through snapshot and rotation. There can be no suffix
// appended between sampling this offset and replacing the journal.
func (s *Store) compactSearchJournal(offset int64, sequence uint64) error {
	path := searchJournalPath(s.path)
	header, err := encodeSearchLine(searchJournalHeader{searchJournalFormat, s.st.SearchInstance, sequence})
	if err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != offset {
		return errors.New("搜索额度日志长度变化，保留原日志")
	}
	if offset == int64(len(header)) {
		return nil
	}
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "search-checkpoint-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }()
	if _, err = f.Write(header); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	// Keep the old inode until the directory confirms the replacement. Even
	// if rollback itself fails the complete original remains available.
	previous := tmp + ".previous"
	if err = os.Link(path, previous); err != nil {
		return err
	}
	if err = os.Rename(tmp, path); err != nil {
		_ = os.Remove(previous)
		return err
	}
	if err = syncUsageDirectory(dir); err != nil {
		if restoreErr := os.Rename(previous, path); restoreErr != nil {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.freezeSearch(errors.Join(err, restoreErr))
		}
		if syncErr := syncUsageDirectory(dir); syncErr != nil {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.freezeSearch(syncErr)
		}
		return err
	}
	s.searchJournalSize = int64(len(header))
	return os.Remove(previous)
}
