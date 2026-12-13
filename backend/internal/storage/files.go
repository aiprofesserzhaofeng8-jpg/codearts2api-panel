package storage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

// Path 返回状态文件路径。
func (s *Store) Path() string { return s.path }

// Save 原子写回状态文件。
//
// 并发安全：saveMu 保证同一时刻只有一个 goroutine 在写；临时文件名带随机后缀，
// 即使有第二个进程共享同一个状态文件也不会互相截断。
func (s *Store) Save() error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	s.journalMu.Lock()
	s.mu.Lock()
	if err := s.hashPasswordLocked(); err != nil {
		s.mu.Unlock()
		s.journalMu.Unlock()
		return err
	}
	// Settled entries are immutable. Retention advances slice headers and new
	// settlements append beyond this prefix. Capture both prefixes with their
	// journal offset, and serialize mutable configuration while holding mu.
	state := *s.st
	logs, history := state.Logs, state.UsageRecords
	state.Logs, state.UsageRecords = nil, nil
	meta, err := state.MarshalJSON()
	searchOffset := s.searchJournalSize
	sequence, offset := s.st.UsageSequence, s.journalSize
	s.mu.Unlock()
	s.journalMu.Unlock()
	if err != nil {
		return err
	}
	if err := s.writeStateFile(func(f *os.File) error {
		return writeHistorySnapshot(f, meta, logs, history)
	}); err != nil {
		return err
	}
	// The snapshot's rename must be durable before removing its journal prefix.
	if err := syncUsageDirectory(filepath.Dir(s.path)); err != nil {
		return err
	}
	var searchErr error
	if s.searchJournalErr == nil && state.SearchSequence != nil && searchOffset > 0 {
		searchErr = s.compactSearchJournal(searchOffset, *state.SearchSequence)
	}
	s.journalMu.Lock()
	defer s.journalMu.Unlock()
	err = s.compactUsageJournal(offset)
	s.mu.Lock()
	s.usageBaseReady = true
	if err != nil {
		s.journalErr = err
	} else if s.st.UsageSequence == sequence {
		// A later failed settlement must not be cleared by an older snapshot.
		s.journalErr = nil
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return searchErr
}

// Reuse the schema codec for account credentials and all metadata. The two
// history arrays are appended incrementally to bound the encoding buffer.
func writeHistorySnapshot(out io.Writer, meta []byte, logs, history []LogEntry) error {
	if logs == nil && len(history) == 0 {
		var indented bytes.Buffer
		if err := json.Indent(&indented, meta, "", "  "); err != nil {
			return err
		}
		_, err := indented.WriteTo(out)
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(meta, &fields); err != nil {
		return err
	}
	delete(fields, "logs")
	header, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(out, 64<<10)
	if _, err = w.Write(header[:len(header)-1]); err != nil {
		return err
	}
	writeEntries := func(field string, entries []LogEntry) error {
		if _, err := w.WriteString(",\n  \"" + field + "\": "); err != nil {
			return err
		}
		if entries == nil {
			_, err := w.WriteString("null")
			return err
		}
		if err := w.WriteByte('['); err != nil {
			return err
		}
		enc := json.NewEncoder(w)
		for i := range entries {
			if i > 0 {
				if err := w.WriteByte(','); err != nil {
					return err
				}
			}
			if err := enc.Encode(&entries[i]); err != nil {
				return err
			}
		}
		return w.WriteByte(']')
	}
	if err := writeEntries("logs", logs); err != nil {
		return err
	}
	if len(history) > 0 {
		if err := writeEntries("usage_records", history); err != nil {
			return err
		}
	}
	if _, err := w.WriteString("\n}"); err != nil {
		return err
	}
	return w.Flush()
}

// writeState requires saveMu. Callers may additionally hold mu for a transaction.
func (s *Store) writeState(raw []byte) error {
	return s.writeStateFile(func(f *os.File) error { _, err := f.Write(raw); return err })
}

func (s *Store) writeStateFile(encode func(*os.File) error) error {
	dir := filepath.Dir(s.path)
	// 目录只给本人：状态文件里是 STS 凭据与 refresh_token，别让同机其他用户
	// 通过目录遍历拿到文件名与备份。
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	// os.CreateTemp 以 0600 创建 —— 状态文件里含 STS 凭据与 refresh_token。
	f, err := os.CreateTemp(dir, filepath.Base(s.path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer func() { _ = os.Remove(tmp) }() // rename 成功后这里是 no-op

	if err := encode(f); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	// A fresh installation first reaches disk here, after its administrator
	// transaction has encoded successfully. Opening the setup wizard stays read-only.
	if s.searchJournalSize == 0 && s.st.SearchJournalEnabled {
		if err := s.createSearchHeader(); err != nil {
			return err
		}
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return err
	}
	if s.searchJournalErr == nil && s.st.SearchSequence != nil {
		s.searchBase = searchCheckpoint{sequence: *s.st.SearchSequence}
	}
	return nil
}
