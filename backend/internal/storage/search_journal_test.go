package storage

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const searchTestMonth = "2026-12"
const searchTestService = "服务甲"

func searchFixture(seq uint64, v searchCount) searchJournalSnapshot {
	return searchJournalSnapshot{Version: 18, Enabled: true, Instance: "fixture-a", Sequence: &seq,
		Catalog: SearchCatalog{Services: []SearchService{{ID: searchTestService, Month: v.Month, Used: v.Used}}}}
}
func searchHeaderLine(t *testing.T, base uint64) string {
	t.Helper()
	line, err := encodeSearchLine(searchJournalHeader{1, "fixture-a", base})
	if err != nil {
		t.Fatal(err)
	}
	return string(line)
}
func searchRecord(seq uint64, op string, before, after searchCount) searchJournalRecord {
	return searchJournalRecord{1, "fixture-a", seq, searchTestService, op, before, after}
}
func searchRecordLine(t *testing.T, r searchJournalRecord) string {
	t.Helper()
	line, err := encodeSearchLine(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(line)
}
func putSearchFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
func readSearchFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestSearchJournalCodec(t *testing.T) {
	h := searchJournalHeader{1, "测试实例", math.MaxUint64 - 1}
	line, err := encodeSearchLine(h)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := decodeSearchHeader(line); err != nil || got != h {
		t.Fatalf("header = %+v, %v", got, err)
	}
	for _, r := range []searchJournalRecord{
		searchRecord(math.MaxUint64, "reserve", searchCount{searchTestMonth, 9007199254740993}, searchCount{searchTestMonth, 9007199254740994}),
		searchRecord(1, "refund", searchCount{searchTestMonth, 1}, searchCount{searchTestMonth, 0}),
	} {
		line := searchRecordLine(t, r)
		got, err := decodeSearchRecord([]byte(line))
		if err != nil || got != r || !strings.HasSuffix(line, "\n") {
			t.Fatalf("record = %+v, %v", got, err)
		}
	}
	r := searchRecord(1, "refund", searchCount{searchTestMonth, 1}, searchCount{searchTestMonth, 0})
	raw := searchRecordLine(t, r)
	for _, tc := range []struct{ name, from, to string }{
		{"unknown_field", `"op":`, `"query":"x","op":`},
		{"duplicate_key", `"used":0`, `"used":1,"used":0`},
		{"missing_zero", `,"used":0`, ""},
		{"null_count", `"used":0`, `"used":null`},
		{"negative", `"used":0`, `"used":-1`},
		{"bad_month", "2026-12", "2026-13"},
		{"bad_operation", "refund", "reset"},
		{"bad_format", `"format":1`, `"format":2`},
		{"invalid_refund", `"used":1`, `"used":3`},
		{"invalid_reserve", "refund", "reserve"},
		{"second_object", "}\n", "}{}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := decodeSearchRecord([]byte(strings.Replace(raw, tc.from, tc.to, 1))); err == nil {
				t.Fatal("accepted invalid record")
			}
		})
	}
	r.Op = "invalid"
	if line, err := encodeSearchLine(r); err == nil || len(line) != 0 {
		t.Fatal("encoded invalid candidate")
	}
}

// These are on-disk outcomes at each interruption, including an acknowledged
// write and an unacknowledged write that left exactly the same complete bytes.
func TestSearchJournalCrashRecovery(t *testing.T) {
	old := searchCount{"2026-11", 90}
	one, two, zero := searchCount{searchTestMonth, 1}, searchCount{searchTestMonth, 2}, searchCount{searchTestMonth, 0}
	a := searchRecordLine(t, searchRecord(1, "reserve", old, one))
	b := searchRecordLine(t, searchRecord(2, "reserve", one, two))
	c := searchRecordLine(t, searchRecord(3, "refund", two, one))
	refund := searchRecordLine(t, searchRecord(2, "refund", one, zero))
	for _, tc := range []struct {
		name             string
		base, checkpoint uint64
		initial          searchCount
		complete, tail   string
		wantSeq          uint64
		want             searchCount
	}{
		{"before_write", 0, 0, old, "", "", 0, old},
		{"confirmed_rollback", 0, 0, old, "", "", 0, old},
		{"short_write", 0, 0, old, "", a[:17], 0, old},
		{"unconfirmed_sync_complete_bytes", 0, 0, old, a, "", 1, one},
		{"synced_before_dispatch_utc_rollover", 0, 0, old, a, "", 1, one},
		{"unknown_upstream_refund", 0, 0, old, a, strings.TrimSuffix(refund, "\n"), 1, one},
		{"refund_before_return", 0, 0, old, a + refund, "", 2, zero},
		{"checkpoint_before_compaction", 0, 2, two, a + b + c, "", 3, one},
		{"compacted", 2, 2, two, c, "", 3, one},
		{"manual_three_transitions", 0, 0, old, a + b + c, "", 3, one},
		{"large_torn_tail", 0, 0, old, a, strings.Repeat("x", 2*maxSearchLine), 1, one},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			st := searchFixture(tc.checkpoint, tc.initial)
			mainRaw, err := json.Marshal(st)
			if err != nil {
				t.Fatal(err)
			}
			putSearchFile(t, path, string(mainRaw))
			complete := searchHeaderLine(t, tc.base) + tc.complete
			putSearchFile(t, searchJournalPath(path), complete+tc.tail)
			for range 2 {
				var recovered searchJournalSnapshot
				if err := json.Unmarshal([]byte(readSearchFile(t, path)), &recovered); err != nil {
					t.Fatal(err)
				}
				if err := replaySearchJournal(path, &recovered, ""); err != nil {
					t.Fatal(err)
				}
				service := recovered.Catalog.Services[0]
				if *recovered.Sequence != tc.wantSeq || (searchCount{service.Month, service.Used}) != tc.want {
					t.Fatalf("seq %d, count %s/%d", *recovered.Sequence, service.Month, service.Used)
				}
				if readSearchFile(t, searchJournalPath(path)) != complete || readSearchFile(t, path) != string(mainRaw) {
					t.Fatal("changed snapshot or complete prefix")
				}
			}
		})
	}
}

func TestSearchJournalRefusesCorruption(t *testing.T) {
	zero, one := searchCount{}, searchCount{searchTestMonth, 1}
	a := searchRecordLine(t, searchRecord(1, "reserve", zero, one))
	h := searchHeaderLine(t, 0)
	for _, tc := range []struct {
		name, raw  string
		checkpoint uint64
	}{
		{"empty_file", "", 0}, {"no_header", a, 0}, {"partial_header", strings.TrimSuffix(h, "\n"), 0},
		{"missing_base", strings.Replace(h, `,"base_sequence":0`, "", 1), 0},
		{"wrong_generation", strings.Replace(h, "fixture-a", "fixture-b", 1), 0},
		{"record_generation", h + strings.Replace(a, "fixture-a", "fixture-b", 1), 0},
		{"duplicate", h + a + a, 0}, {"duplicate_in_prefix", h + a + a, 1},
		{"gap", h + strings.Replace(a, `"sequence":1`, `"sequence":2`, 1), 0},
		{"base_ahead", searchHeaderLine(t, 1), 0}, {"checkpoint_ahead", h + a, 2},
		{"bad_complete_after_valid", h + a + "{\npartial", 0},
		{"bad_before", h + a + searchRecordLine(t, searchRecord(2, "reserve", zero, one)), 0},
		{"deleted_service", h + strings.Replace(a, searchTestService, "deleted-id", 1), 0},
		{"oversized_complete", h + strings.Repeat("x", maxSearchLine) + "\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			putSearchFile(t, searchJournalPath(path), tc.raw)
			st := searchFixture(tc.checkpoint, zero)
			if err := replaySearchJournal(path, &st, ""); err == nil {
				t.Fatal("accepted corrupt journal")
			}
			if *st.Sequence != tc.checkpoint || st.Catalog.Services[0].Used != 0 || readSearchFile(t, searchJournalPath(path)) != tc.raw {
				t.Fatal("published partial recovery or destroyed evidence")
			}
		})
	}
	t.Run("deleted_before_checkpoint", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.json")
		putSearchFile(t, searchJournalPath(path), h+strings.Replace(a, searchTestService, "deleted-id", 1))
		st := searchFixture(1, zero)
		if err := replaySearchJournal(path, &st, ""); err != nil || st.Catalog.Services[0].Used != 0 || len(st.Catalog.Services) != 1 {
			t.Fatal("revived deleted service", err)
		}
	})
}

func TestSearchJournalTailRepairFailure(t *testing.T) {
	for _, truncateFirst := range []bool{false, true} {
		name := "truncate_failed"
		if truncateFirst {
			name = "sync_failed_after_truncate"
		}
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "records")
			one := searchCount{searchTestMonth, 1}
			st := searchFixture(0, one)
			refund := searchRecordLine(t, searchRecord(1, "refund", one, searchCount{searchTestMonth, 0}))
			raw := refund + "partial"
			putSearchFile(t, path, raw)
			diskErr := errors.New("injected disk error")
			err := replaySearchRecords(bufio.NewReaderSize(strings.NewReader(raw), maxSearchLine), &st, searchJournalHeader{1, st.Instance, 0}, 0, int64(len(raw)), func(offset int64) error {
				if offset != int64(len(refund)) {
					t.Fatalf("bad truncate offset %d", offset)
				}
				if truncateFirst {
					if err := os.Truncate(path, offset); err != nil {
						t.Fatal(err)
					}
				}
				return diskErr
			})
			if !errors.Is(err, diskErr) || *st.Sequence != 0 || st.Catalog.Services[0].Used != 1 {
				t.Fatalf("unconfirmed repair released quota: %v", err)
			}
		})
	}
}

func TestSearchJournalStartup(t *testing.T) {
	header := searchHeaderLine(t, 0)
	for _, tc := range []struct {
		name    string
		version int
		sidecar *string
		marker  string
		ok      bool
	}{
		{"v17_no_log", 17, nil, "", true},
		{"v17_matching_prebuild", 17, &header, "fixture-a", true},
		{"v17_no_intent", 17, &header, "", false},
		{"v17_wrong_intent", 17, &header, "fixture-b", false},
		{"v18_required_missing", 18, nil, "", false},
		{"v18_header_only", 18, &header, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			st := searchFixture(0, searchCount{})
			if tc.version == 17 {
				st = searchJournalSnapshot{Version: 17}
			}
			if tc.sidecar != nil {
				putSearchFile(t, searchJournalPath(path), *tc.sidecar)
			}
			if err := replaySearchJournal(path, &st, tc.marker); (err == nil) != tc.ok {
				t.Fatalf("startup %v", err)
			}
		})
	}
	for name, raw := range map[string]string{
		"v17_nonzero_base":         searchHeaderLine(t, 1),
		"v17_prebuilt_with_tail":   header + "{",
		"v17_prebuilt_with_record": header + searchRecordLine(t, searchRecord(1, "reserve", searchCount{}, searchCount{searchTestMonth, 1})),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			putSearchFile(t, searchJournalPath(path), raw)
			if err := replaySearchJournal(path, &searchJournalSnapshot{Version: 17}, "fixture-a"); err == nil || readSearchFile(t, searchJournalPath(path)) != raw {
				t.Fatal("accepted or modified ambiguous prebuild")
			}
		})
	}
}

func TestSearchJournalInstallationEvidence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := checkNoSearchJournal(path); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", searchHeaderLine(t, 0), "damaged"} {
		putSearchFile(t, searchJournalPath(path), raw)
		if err := checkNoSearchJournal(path); err == nil {
			t.Fatal("existing artifact accepted for setup")
		}
	}
}

func TestSearchJournalProductionSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Save(); err != nil {
		t.Fatal(err)
	}
	raw := []byte(readSearchFile(t, path))
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["version"]) != "17" || fields["search_sequence"] != nil || fields["search_instance"] != nil || fields["search_journal_enabled"] != nil {
		t.Fatal("production wrote journal metadata")
	}
	if err = checkNoSearchJournal(path); err != nil {
		t.Fatal(err)
	}
	fields["version"] = json.RawMessage("18")
	fields["search_sequence"] = json.RawMessage("0")
	fields["search_instance"] = json.RawMessage(`"fixture-a"`)
	fields["search_journal_enabled"] = json.RawMessage("true")
	raw, err = json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	putSearchFile(t, path, string(raw))
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "版本 18 高于本程序支持的 17") {
		t.Fatalf("version guard: %v", err)
	}
	if !bytes.Equal([]byte(readSearchFile(t, path)), raw) {
		t.Fatal("rejected snapshot overwritten")
	}
}
