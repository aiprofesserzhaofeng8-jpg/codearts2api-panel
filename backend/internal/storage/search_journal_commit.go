package storage

import (
	"errors"
	"io"
	"os"
)

type searchCheckpoint struct {
	sequence uint64
	before   map[string]searchCount
}

type searchAppendFile interface {
	io.WriterAt
	Stat() (os.FileInfo, error)
	Truncate(int64) error
	Sync() error
	Close() error
}

func openSearchAppendFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDWR, 0)
}

func (s *Store) freezeSearch(err error) error {
	s.searchJournalErr = err
	s.st.frozenSearch = &s.searchBase
	return ErrUsagePersistence
}

// Caller holds saveMu then mu. The main snapshot already exists because
// installing a limited service is itself a strict configuration transaction.
func (s *Store) commitSearchCount(i int, old, next SearchService, op string) error {
	if s.st.SearchSequence == nil || s.searchJournalSize == 0 {
		return ErrUsagePersistence
	}
	seq := *s.st.SearchSequence + 1
	record := searchJournalRecord{searchJournalFormat, s.st.SearchInstance, seq, old.ID, op, searchCount{old.Month, old.Used}, searchCount{next.Month, next.Used}}
	line, err := encodeSearchLine(record)
	if err != nil {
		return err
	}
	path := searchJournalPath(s.path)
	var f searchAppendFile
	if s.searchOpen != nil {
		f, err = s.searchOpen(path)
	} else {
		f, err = openSearchAppendFile(path)
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() != s.searchJournalSize {
		return s.freezeSearch(errors.New("搜索额度日志长度已变更"))
	}
	n, err := f.WriteAt(line, s.searchJournalSize)
	if err == nil && n != len(line) {
		err = io.ErrShortWrite
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		if undo := f.Truncate(s.searchJournalSize); undo != nil {
			return s.freezeSearch(undo)
		}
		if undo := f.Sync(); undo != nil {
			return s.freezeSearch(undo)
		}
		return err
	}
	if s.searchBase.before == nil {
		s.searchBase.before = make(map[string]searchCount)
	}
	if _, ok := s.searchBase.before[old.ID]; !ok {
		s.searchBase.before[old.ID] = record.Before
	}
	s.searchJournalSize += int64(n)
	s.st.SearchSequence = &seq
	s.st.ExternalSearch.Services[i] = next
	return nil
}
