package db

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"drug_tool/internal/models"
)

// Store manages file-based JSON storage for snapshots and changes
type Store struct {
	dataDir  string
	mu       sync.RWMutex
}

// NewStore creates a new file-based store
func NewStore(dataDir string) *Store {
	os.MkdirAll(filepath.Join(dataDir, "snapshots"), 0755)
	os.MkdirAll(filepath.Join(dataDir, "changes"), 0755)
	return &Store{dataDir: dataDir}
}

// SaveSnapshot saves a snapshot with all its records
func (s *Store) SaveSnapshot(snapshot *models.Snapshot, records []models.DrugRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sf := &models.SnapshotFile{
		Snapshot: *snapshot,
		Records:  records,
	}

	data, err := sf.ToJSON()
	if err != nil {
		return fmt.Errorf("marshal snapshot: %w", err)
	}

	filename := filepath.Join(s.dataDir, "snapshots", fmt.Sprintf("snapshot_%d.json", snapshot.ID))
	if err := os.WriteFile(filename, data, 0644); err != nil {
		return fmt.Errorf("write snapshot file: %w", err)
	}

	// Also write as current.json
	if err := os.WriteFile(filepath.Join(s.dataDir, "current.json"), data, 0644); err != nil {
		return fmt.Errorf("write current.json: %w", err)
	}

	return nil
}

// LoadSnapshot loads a snapshot by ID (0 = latest)
func (s *Store) LoadSnapshot(id int64) (*models.SnapshotFile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var data []byte
	var err error

	if id == 0 {
		data, err = os.ReadFile(filepath.Join(s.dataDir, "current.json"))
	} else {
		data, err = os.ReadFile(filepath.Join(s.dataDir, "snapshots", fmt.Sprintf("snapshot_%d.json", id)))
	}

	if err != nil {
		return nil, fmt.Errorf("read snapshot: %w", err)
	}

	return models.SnapshotFileFromJSON(data)
}

// ListSnapshots returns all snapshots sorted by ID descending
func (s *Store) ListSnapshots() ([]models.Snapshot, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(filepath.Join(s.dataDir, "snapshots"))
	if err != nil {
		return nil, fmt.Errorf("list snapshots: %w", err)
	}

	var snapshots []models.Snapshot
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "snapshot_") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dataDir, "snapshots", entry.Name()))
		if err != nil {
			continue
		}
		var sf models.SnapshotFile
		if err := json.Unmarshal(data, &sf); err != nil {
			continue
		}
		snapshots = append(snapshots, sf.Snapshot)
	}

	sort.Slice(snapshots, func(i, j int) bool {
		return snapshots[i].ID > snapshots[j].ID
	})

	return snapshots, nil
}

// GetNextSnapshotID returns the next snapshot ID
func (s *Store) GetNextSnapshotID() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, _ := os.ReadDir(filepath.Join(s.dataDir, "snapshots"))
	maxID := int64(0)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "snapshot_") && strings.HasSuffix(entry.Name(), ".json") {
			idStr := strings.TrimPrefix(entry.Name(), "snapshot_")
			idStr = strings.TrimSuffix(idStr, ".json")
			id, err := strconv.ParseInt(idStr, 10, 64)
			if err == nil && id > maxID {
				maxID = id
			}
		}
	}
	return maxID + 1
}

// SaveChanges saves change records for a snapshot
func (s *Store) SaveChanges(snapshotID int64, changes []models.ChangeRecord) error {
	if len(changes) == 0 {
		return nil
	}
	data, err := json.MarshalIndent(changes, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal changes: %w", err)
	}
	filename := filepath.Join(s.dataDir, "changes", fmt.Sprintf("changes_%d.json", snapshotID))
	return os.WriteFile(filename, data, 0644)
}

// LoadChanges loads change records for a snapshot
func (s *Store) LoadChanges(snapshotID int64) ([]models.ChangeRecord, error) {
	data, err := os.ReadFile(filepath.Join(s.dataDir, "changes", fmt.Sprintf("changes_%d.json", snapshotID)))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var changes []models.ChangeRecord
	if err := json.Unmarshal(data, &changes); err != nil {
		return nil, err
	}
	return changes, nil
}

// Search searches records in a snapshot with keyword matching and pagination
func (s *Store) Search(snapshotID int64, keyword, section, searchField string, page, pageSize int) (*models.SearchResult, error) {
	return s.SearchMulti(snapshotID, keyword, section, searchField, "", "", "", "", page, pageSize)
}

// SearchMulti supports field-specific filters: acceptID, drugName, company, indication
func (s *Store) SearchMulti(snapshotID int64, keyword, section, searchField, acceptID, drugName, company, indication string, page, pageSize int) (*models.SearchResult, error) {
	sf, err := s.LoadSnapshot(snapshotID)
	if err != nil {
		return nil, err
	}

	keyword = strings.TrimSpace(strings.ToLower(keyword))
	acceptID = strings.TrimSpace(strings.ToLower(acceptID))
	drugName = strings.TrimSpace(strings.ToLower(drugName))
	company = strings.TrimSpace(strings.ToLower(company))
	indication = strings.TrimSpace(strings.ToLower(indication))
	if searchField == "" { searchField = "all" }

	hasFieldFilter := acceptID != "" || drugName != "" || company != "" || indication != ""

	var filtered []models.DrugRecord

	for _, r := range sf.Records {
		// Apply section filter
		if section != "" && section != "all" && r.Section != section {
			continue
		}

		// Apply field-specific filters (AND logic)
		if acceptID != "" && !strings.Contains(strings.ToLower(r.AcceptID), acceptID) {
			continue
		}
		if drugName != "" && !strings.Contains(strings.ToLower(r.DrugName), drugName) {
			continue
		}
		if company != "" && !strings.Contains(strings.ToLower(r.Company), company) {
			continue
		}
		if indication != "" && !strings.Contains(strings.ToLower(r.Indication), indication) {
			continue
		}

		// Apply keyword search (fallback when no field-specific filter)
		if keyword != "" && !hasFieldFilter {
			kw := strings.ToLower(keyword)
			var match bool
			switch searchField {
			case "drug_name":
				match = strings.Contains(strings.ToLower(r.DrugName), kw)
			case "company":
				match = strings.Contains(strings.ToLower(r.Company), kw)
			case "indication":
				match = strings.Contains(strings.ToLower(r.Indication), kw)
			case "accept_id":
				match = strings.Contains(strings.ToLower(r.AcceptID), kw)
			default:
				match = strings.Contains(strings.ToLower(r.AcceptID), kw) ||
					strings.Contains(strings.ToLower(r.DrugName), kw) ||
					strings.Contains(strings.ToLower(r.Company), kw) ||
					strings.Contains(strings.ToLower(r.Indication), kw) ||
					strings.Contains(strings.ToLower(r.ApplyType), kw) ||
					strings.Contains(strings.ToLower(r.RegisterKind), kw)
			}
			if !match {
				continue
			}
		}

		filtered = append(filtered, r)
	}

	total := len(filtered)

	start := (page - 1) * pageSize
	if start >= total {
		filtered = nil
	} else {
		end := start + pageSize
		if end > total {
			end = total
		}
		filtered = filtered[start:end]
	}

	changes, _ := s.LoadChanges(snapshotID)

	result := &models.SearchResult{
		Records:      filtered,
		Total:        total,
		Page:         page,
		PageSize:     pageSize,
		SnapshotID:   sf.Snapshot.ID,
		SnapshotDate: sf.Snapshot.RunDate,
		Changes:      changes,
		HasChanges:   len(changes) > 0,
	}

	return result, nil
}

// GetSnapshotByDate returns the snapshot for a specific date (YYYY-MM-DD)
func (s *Store) GetSnapshotByDate(date string) (*models.SnapshotFile, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, _ := os.ReadDir(filepath.Join(s.dataDir, "snapshots"))
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "snapshot_") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dataDir, "snapshots", entry.Name()))
		if err != nil {
			continue
		}
		var sf models.SnapshotFile
		if err := json.Unmarshal(data, &sf); err != nil {
			continue
		}
		if strings.HasPrefix(sf.Snapshot.RunDate, date) {
			return &sf, nil
		}
	}
	return nil, fmt.Errorf("snapshot not found for date: %s", date)
}

// GetLatestSnapshotID returns the latest snapshot ID
func (s *Store) GetLatestSnapshotID() int64 {
	sf, err := s.LoadSnapshot(0)
	if err != nil {
		return 0
	}
	return sf.Snapshot.ID
}

// GetRecordCount returns total records for a snapshot
func (s *Store) GetRecordCount(snapshotID int64) int {
	sf, err := s.LoadSnapshot(snapshotID)
	if err != nil {
		return 0
	}
	return len(sf.Records)
}

const timeFormat = time.RFC3339
