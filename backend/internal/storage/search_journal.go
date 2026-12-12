package storage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

const searchJournalFormat = 1
const maxSearchLine = 64 << 10 // including the terminating newline

// Projection of the main snapshot, decoded from the same bytes as State at startup.
// Presence matters: a missing checkpoint must never be interpreted as sequence zero.
type searchJournalSnapshot struct {
	Version  int           `json:"version"`
	Enabled  bool          `json:"search_journal_enabled"`
	Instance string        `json:"search_instance"`
	Sequence *uint64       `json:"search_sequence"`
	Catalog  SearchCatalog `json:"external_search"`
}

type searchJournalHeader struct {
	Format   int    `json:"format"`
	Instance string `json:"instance"`
	Base     uint64 `json:"base_sequence"`
}

type searchCount struct {
	Month string `json:"month"`
	Used  int64  `json:"used"`
}

type searchJournalRecord struct {
	Format   int         `json:"format"`
	Instance string      `json:"instance"`
	Sequence uint64      `json:"sequence"`
	Service  string      `json:"service_id"`
	Op       string      `json:"op"`
	Before   searchCount `json:"before"`
	After    searchCount `json:"after"`
}

var errSearchJournalFormat = errors.New("搜索额度日志格式无效")

// A closed set of required, non-null keys. In particular, omitted used:0,
// duplicate fields and trailing JSON values must not become valid refunds.
func decodeSearchObject(raw []byte, fields map[string]any) error {
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return errSearchJournalFormat
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := d.Token(); err != nil || tok != json.Delim('{') {
		return errSearchJournalFormat
	}
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] == nil {
			return errSearchJournalFormat
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil || bytes.Equal(value, []byte("null")) {
			return errSearchJournalFormat
		}
		if err := json.Unmarshal(value, fields[name]); err != nil {
			return errSearchJournalFormat
		}
		delete(fields, name)
	}
	if len(fields) != 0 {
		return errSearchJournalFormat
	}
	return nil
}

func (v *searchCount) UnmarshalJSON(raw []byte) error {
	return decodeSearchObject(raw, map[string]any{"month": &v.Month, "used": &v.Used})
}

func validSearchInstance(s string) bool { return strings.TrimSpace(s) != "" && utf8.ValidString(s) }

func (h searchJournalHeader) valid() bool {
	return h.Format == searchJournalFormat && validSearchInstance(h.Instance)
}

func decodeSearchHeader(raw []byte) (searchJournalHeader, error) {
	var h searchJournalHeader
	if err := decodeSearchObject(raw, map[string]any{"format": &h.Format, "instance": &h.Instance, "base_sequence": &h.Base}); err != nil || !h.valid() {
		return h, errSearchJournalFormat
	}
	return h, nil
}

func (v searchCount) valid() bool {
	if v.Month == "" {
		return v.Used == 0
	}
	_, err := time.Parse("2006-01", v.Month)
	return err == nil && v.Used >= 0
}

func (r searchJournalRecord) valid() bool {
	if r.Format != searchJournalFormat || !validSearchInstance(r.Instance) || r.Sequence == 0 ||
		r.Service == "" || !utf8.ValidString(r.Service) || !r.Before.valid() || !r.After.valid() || r.After.Month == "" {
		return false
	}
	switch r.Op {
	case "reserve":
		if r.Before.Month != r.After.Month {
			return r.After.Used == 1
		}
		return r.After.Used > 0 && r.After.Used-1 == r.Before.Used
	case "refund":
		return r.Before.Month == r.After.Month && r.Before.Used > 0 && r.Before.Used-1 == r.After.Used
	}
	return false
}

func decodeSearchRecord(raw []byte) (searchJournalRecord, error) {
	var r searchJournalRecord
	if err := decodeSearchObject(raw, map[string]any{
		"format": &r.Format, "instance": &r.Instance, "sequence": &r.Sequence, "service_id": &r.Service,
		"op": &r.Op, "before": &r.Before, "after": &r.After,
	}); err != nil || !r.valid() {
		return r, errSearchJournalFormat
	}
	return r, nil
}

func encodeSearchLine[T interface {
	searchJournalHeader | searchJournalRecord
	valid() bool
}](v T) ([]byte, error) {
	if !v.valid() {
		return nil, errSearchJournalFormat
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(raw) >= maxSearchLine {
		return nil, errSearchJournalFormat
	}
	return append(raw, '\n'), nil
}

// Bound recovery memory even for a damaged file with no newline. Consume an
// oversized line only to distinguish a corrupt complete record from a torn tail.
func nextSearchLine(reader *bufio.Reader) ([]byte, error) {
	line, err := reader.ReadSlice('\n')
	if !errors.Is(err, bufio.ErrBufferFull) {
		return line, err
	}
	for errors.Is(err, bufio.ErrBufferFull) {
		_, err = reader.ReadSlice('\n')
	}
	if err == nil {
		return nil, errSearchJournalFormat
	}
	return nil, err
}

func searchJournalPath(statePath string) string { return statePath + ".search.jsonl" }

// Called only on the fresh-install path (after checking the snapshot is absent).
// Even an empty sidecar or dangling symlink is evidence of an existing installation.
func checkNoSearchJournal(statePath string) error {
	_, err := os.Lstat(searchJournalPath(statePath))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return errors.New("检测到搜索额度日志，请恢复配套主状态文件")
}

// Startup only. The caller owns this unpublished snapshot. A2 must call this
// before any automatic Save. A migration instance comes from the independently
// persisted migration intent, never from the sidecar under examination.
func replaySearchJournal(statePath string, st *searchJournalSnapshot, migrationInstance string) error {
	return readSearchJournal(statePath, st, migrationInstance, true)
}

// Preflight replays into an unpublished copy and leaves repairs to startup.
func readSearchJournal(statePath string, st *searchJournalSnapshot, migrationInstance string, repair bool) error {
	legacy := st.Version == 17
	if legacy {
		if st.Enabled || st.Instance != "" || st.Sequence != nil {
			return errors.New("旧主状态含有搜索日志元数据")
		}
	} else if st.Version != StateVersion || !st.Enabled || !validSearchInstance(st.Instance) || st.Sequence == nil {
		return errors.New("搜索额度检查点无效")
	}

	path := searchJournalPath(statePath)
	info, err := os.Lstat(path)
	if legacy && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("搜索额度日志必须为普通文件")
	}
	mode := os.O_RDONLY
	if repair {
		mode = os.O_RDWR
	}
	f, err := os.OpenFile(path, mode, 0)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	if repair {
		if err := f.Chmod(0600); err != nil {
			return err
		}
	}
	reader := bufio.NewReaderSize(f, maxSearchLine)
	line, err := nextSearchLine(reader)
	if err != nil {
		return fmt.Errorf("搜索额度日志缺少完整格式头: %w", err)
	}
	h, err := decodeSearchHeader(line)
	if err != nil {
		return err
	}
	if legacy {
		if h.Instance != migrationInstance || h.Base != 0 || info.Size() != int64(len(line)) {
			return errors.New("预建搜索额度日志与迁移标记或初始检查点不符")
		}
		return nil
	}
	return replaySearchRecords(reader, st, h, int64(len(line)), info.Size(), func(offset int64) error {
		if !repair {
			return nil
		}
		if err := f.Truncate(offset); err != nil {
			return err
		}
		return f.Sync()
	})
}

func replaySearchRecords(reader *bufio.Reader, st *searchJournalSnapshot, h searchJournalHeader, offset, size int64, repairTail func(int64) error) error {
	checkpoint := *st.Sequence
	if h.Instance != st.Instance || h.Base > checkpoint {
		return errors.New("搜索额度日志与主状态不匹配")
	}
	seq := h.Base
	// Stage counters only. A corrupt later line or failed tail sync must not
	// publish an earlier refund, or advance the caller's checkpoint.
	pending := make(map[int]searchCount)
	for {
		line, err := nextSearchLine(reader)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		r, err := decodeSearchRecord(line)
		if err != nil || r.Instance != h.Instance || r.Sequence != seq+1 {
			return fmt.Errorf("字节偏移 %d 的搜索额度记录无效", offset)
		}
		seq = r.Sequence
		offset += int64(len(line))
		if seq <= checkpoint {
			continue
		}
		i := st.Catalog.index(r.Service)
		if i < 0 {
			return fmt.Errorf("搜索额度序号 %d 引用不存在的服务", seq)
		}
		before, ok := pending[i]
		if !ok {
			v := st.Catalog.Services[i]
			before = searchCount{v.Month, v.Used}
		}
		if before != r.Before {
			return fmt.Errorf("搜索额度序号 %d 的前值与状态不符", seq)
		}
		pending[i] = r.After
	}
	if seq < checkpoint {
		return errors.New("搜索额度日志未覆盖主状态检查点")
	}
	if offset < size {
		if err := repairTail(offset); err != nil {
			return err
		}
	}
	for i, v := range pending {
		st.Catalog.Services[i].Month, st.Catalog.Services[i].Used = v.Month, v.Used
	}
	*st.Sequence = seq
	return nil
}
