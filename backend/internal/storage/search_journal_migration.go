package storage

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const searchMigrationSuffix = ".search-migration"

// A durable intent pairs a prebuilt header to the old snapshot. A partially
// written intent is evidence of an interrupted migration and requires repair.
func readSearchIntent(path string) (string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSearchLine {
		return "", errSearchJournalFormat
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var h searchJournalHeader
	h, err = decodeSearchHeader(raw)
	if err != nil || h.Base != 0 || !strings.HasSuffix(string(raw), "\n") {
		return "", errSearchJournalFormat
	}
	return h.Instance, nil
}

func checkSearchArtifactsAbsent(path string) error {
	if err := checkNoSearchJournal(path); err != nil {
		return err
	}
	instance, err := readSearchIntent(path + searchMigrationSuffix)
	if err != nil {
		return err
	}
	if instance != "" {
		return errors.New("主状态缺失但搜索额度迁移标记存在")
	}
	return nil
}

func (s *Store) enableSearchJournal(instance string) {
	s.st.SearchInstance = instance
	s.st.SearchJournalEnabled = true
	s.st.SearchSequence = new(uint64)
}

func (s *Store) createSearchHeader() error {
	line, err := encodeSearchLine(searchJournalHeader{searchJournalFormat, s.st.SearchInstance, 0})
	if err != nil {
		return err
	}
	if err := writeInstallationFile(searchJournalPath(s.path), line, 0600); err != nil {
		return err
	}
	s.searchJournalSize = int64(len(line))
	return nil
}

// Startup is single-threaded. The caller replays the usage ledger before
// committing the migrated main snapshot and deleting this instance's intent.
func (s *Store) openSearchJournal(migrate bool) (string, error) {
	intentPath := s.path + searchMigrationSuffix
	instance, err := readSearchIntent(intentPath)
	if err != nil {
		return "", err
	}
	path := searchJournalPath(s.path)
	if migrate {
		if instance == "" {
			if err := checkNoSearchJournal(s.path); err != nil {
				return "", err
			}
			instance = rand.Text()
			line, err := encodeSearchLine(searchJournalHeader{searchJournalFormat, instance, 0})
			if err != nil {
				return "", err
			}
			if err := writeInstallationFile(intentPath, line, 0600); err != nil {
				return "", err
			}
		}
		s.enableSearchJournal(instance)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			if err := s.createSearchHeader(); err != nil {
				return "", err
			}
		} else if err != nil {
			return "", err
		}
		if err := replaySearchJournal(s.path, &searchJournalSnapshot{Version: 17}, instance); err != nil {
			return "", err
		}
		// A previous process may have died after write but before fsync.
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return "", err
		}
		err = f.Sync()
		closeErr := f.Close()
		if err != nil {
			return "", err
		}
		if closeErr != nil {
			return "", closeErr
		}
		if err := syncUsageDirectory(filepath.Dir(path)); err != nil {
			return "", err
		}
	} else if instance != "" && (instance != s.st.SearchInstance || s.st.SearchSequence == nil || *s.st.SearchSequence != 0) {
		return "", errors.New("搜索额度迁移标记与主状态不符")
	}
	snapshot := searchJournalSnapshot{s.st.Version, s.st.SearchJournalEnabled, s.st.SearchInstance, s.st.SearchSequence, s.st.ExternalSearch}
	snapshot.Catalog.Services = slices.Clone(snapshot.Catalog.Services)
	if err := replaySearchJournal(s.path, &snapshot, ""); err != nil {
		return "", err
	}
	for i, v := range snapshot.Catalog.Services {
		old := s.st.ExternalSearch.Services[i]
		if old.Used != v.Used || old.Month != v.Month {
			if s.searchBase.before == nil {
				s.searchBase.before = map[string]searchCount{}
			}
			s.searchBase.before[v.ID] = searchCount{old.Month, old.Used}
		}
	}
	s.st.ExternalSearch.Services = snapshot.Catalog.Services
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	s.searchJournalSize = info.Size()
	return instance, nil
}
