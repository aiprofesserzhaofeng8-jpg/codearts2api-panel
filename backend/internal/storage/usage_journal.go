package storage

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

type usagePersistenceUnavailable struct{}

func (*usagePersistenceUnavailable) Error() string {
	return "用量账本暂时无法保存，已暂停新请求；请检查磁盘或目录权限"
}
func (*usagePersistenceUnavailable) ServiceUnavailable() bool  { return true }
func (*usagePersistenceUnavailable) NonRetryableRequest() bool { return true }

var ErrUsagePersistence = &usagePersistenceUnavailable{}

// Only settlement metadata is journaled: no API key, credentials or conversation
// bodies. The monotonic sequence makes replay independent of log retention and
// prevents a saved budget reset/log cleanup from being applied a second time.
type usageJournalRecord struct {
	Sequence uint64   `json:"sequence"`
	KeyHash  string   `json:"key_hash,omitempty"`
	Entry    LogEntry `json:"entry"`
	OutChars int      `json:"out_chars"`
}

func usageKeyHash(key string) string {
	if key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

func (s *Store) usageJournalPath() string { return s.path + ".usage.jsonl" }

// Limit the work under mu and the number of callers sharing a sync failure.
// A lone caller starts immediately; there is no timer or background flusher.
const maxUsageGroup = 64

type usageSettlement struct {
	record usageJournalRecord
	key    string // in memory only; the journal gets its digest
}

type usageGroup struct {
	rows []*usageSettlement
	done chan struct{}
	err  error // published by closing done
}

// Record waits for durable settlement while the handler still owns its budget
// reservation. Only arrivals waiting for the journal can share a file sync.
func (s *Store) Record(e LogEntry, outChars int, keys ...string) error {
	row := &usageSettlement{record: usageJournalRecord{Entry: e, OutChars: outChars}}
	if len(keys) > 0 {
		row.key = keys[0]
	}

	s.mu.Lock()
	prev := s.pendingUsage
	if prev != nil && len(prev.rows) < maxUsageGroup {
		prev.rows = append(prev.rows, row)
		s.mu.Unlock()
		<-prev.done
		return prev.err
	}
	group := &usageGroup{rows: []*usageSettlement{row}, done: make(chan struct{})}
	s.pendingUsage = group
	s.mu.Unlock()

	// A full predecessor may not yet have acquired journalMu. Don't race it
	// for the next sequence range. Never wait for a peer or a lock under mu.
	if prev != nil {
		<-prev.done
	}
	group.err = s.commitUsageGroup(group)
	close(group.done)
	return group.err
}

func (s *Store) commitUsageGroup(group *usageGroup) error {
	s.mu.RLock()
	needsBase := !s.usageBaseReady
	s.mu.RUnlock()
	var persistErr error
	if needsBase {
		// Mostly for direct Store users; the server bootstraps before listening.
		persistErr = s.Save()
	}
	s.journalMu.Lock()
	defer s.journalMu.Unlock()
	s.mu.Lock()
	if s.pendingUsage == group {
		s.pendingUsage = nil // seal; otherwise a full group was already replaced
	}
	if persistErr == nil {
		persistErr = s.journalErr
	}
	for i, row := range group.rows {
		row.record.Sequence = s.st.UsageSequence + uint64(i) + 1
		s.prepareUsageLocked(&row.record.Entry, row.key)
	}
	s.mu.Unlock()

	if persistErr == nil {
		persistErr = s.appendUsageJournal(group.rows)
	}

	s.mu.Lock()
	// Even on failure preserve actual consumption until a successful Save.
	// Advance after EACH entry: wallet IDs depend on the preceding sequence.
	for _, row := range group.rows {
		s.recordPreparedLocked(row.record.Entry, row.record.OutChars, row.key)
		s.st.UsageSequence = row.record.Sequence
	}
	if persistErr != nil {
		s.journalErr = persistErr
	}
	s.mu.Unlock()
	return persistErr
}

func (s *Store) prepareUsageLocked(e *LogEntry, key string) {
	if e.UserID == "" && key != "" {
		for _, k := range s.st.Keys {
			if k.Key == key {
				e.UserID = k.UserID
				break
			}
		}
	}
	if e.Usage.HasMeasurements() {
		// Own the attempt slice before attaching historical price snapshots.
		e.AttemptDetails = append([]RequestAttempt(nil), e.AttemptDetails...)
		e.EstimatedCost = s.costForEntryLocked(e)
	}
	s.prepareConsumerSettlementLocked(e)
}

type usageAppendFile interface {
	io.WriteCloser
	Stat() (os.FileInfo, error)
	Sync() error
}

func openUsageAppendFile(path string) (usageAppendFile, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// Caller holds journalMu. One handle per group, never across compaction.
// Keep independent JSON lines so old readers can replay any complete prefix.
func (s *Store) appendUsageJournal(rows []*usageSettlement) error {
	open := s.usageOpen
	if open == nil {
		open = openUsageAppendFile
	}
	f, err := open(s.usageJournalPath())
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() != s.journalSize {
		return errors.New("用量账本长度已变化，请勿由多个进程共用状态文件")
	}
	for _, row := range rows {
		row.record.KeyHash = usageKeyHash(row.key)
		raw, err := json.Marshal(&row.record)
		if err != nil {
			return err
		}
		n, err := f.Write(append(raw, '\n'))
		s.journalSize += int64(n) // includes a partial write, to checkpoint it safely
		if err != nil {
			return err
		}
		if n != len(raw)+1 {
			return io.ErrShortWrite
		}
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if rows[0].record.Sequence == 1 || info.Size() == 0 {
		// Also cover the initial directory entry, not just file contents.
		return syncUsageDirectory(filepath.Dir(s.path))
	}
	return nil
}

// Startup only. A missing newline is an interrupted append, not a committed
// settlement. Complete but invalid records or sequence gaps fail startup, so
// corruption cannot silently reset a budget to an apparently unused state.
func (s *Store) replayUsageJournal() error {
	f, err := os.OpenFile(s.usageJournalPath(), os.O_RDWR, 0o600)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() > 0 && !s.usageBaseReady {
		return errors.New("用量账本存在但状态快照缺失，请恢复配套状态文件")
	}
	reader := bufio.NewReader(f)
	var previous uint64
	for {
		line, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			if len(line) > 0 {
				if err := f.Truncate(s.journalSize); err != nil {
					return err
				}
				return f.Sync()
			}
			return nil
		}
		if err != nil {
			return err
		}
		var record usageJournalRecord
		if err := json.Unmarshal(line, &record); err != nil {
			return fmt.Errorf("字节偏移 %d 的账本记录无效: %w", s.journalSize, err)
		}
		if record.Sequence == 0 || (previous != 0 && record.Sequence != previous+1) {
			return fmt.Errorf("字节偏移 %d 的账本序号无效", s.journalSize)
		}
		previous = record.Sequence
		s.journalSize += int64(len(line))
		if record.Sequence <= s.st.UsageSequence {
			continue
		}
		if record.Sequence != s.st.UsageSequence+1 {
			return errors.New("用量账本与状态快照的序号不连续")
		}
		key := ""
		if record.KeyHash != "" {
			for _, k := range s.st.Keys {
				if usageKeyHash(k.Key) == record.KeyHash {
					key = k.Key
					break
				}
			}
		}
		s.recordPreparedLocked(record.Entry, record.OutChars, key)
		s.st.UsageSequence = record.Sequence
	}
}

// Remove only the prefix covered by a durably renamed snapshot. Appends can
// continue while that snapshot is written; their suffix is copied unchanged.
// Caller holds journalMu, but not mu, so reads/admission remain available.
func (s *Store) compactUsageJournal(offset int64) error {
	if offset == 0 {
		info, err := os.Stat(s.usageJournalPath())
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() != s.journalSize {
			return errors.New("用量账本文件不可用")
		}
		return nil
	}
	f, err := os.Open(s.usageJournalPath())
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() != s.journalSize || offset > info.Size() {
		return errors.New("用量账本长度异常，未清理已保存记录")
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "usage-journal-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, err := io.Copy(tmp, f)
	if err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), s.usageJournalPath()); err != nil {
		return err
	}
	s.journalSize = n
	return syncUsageDirectory(filepath.Dir(s.path))
}

func syncUsageDirectory(path string) error {
	// Windows does not support fsync on directory handles. File data still uses
	// Sync, and the process-crash recovery contract is the same on both systems.
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
