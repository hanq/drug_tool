package differ

import (
	"drug_tool/internal/models"
)

// DetectChanges compares records from two snapshots and returns change records
// current represents the latest snapshot, previous is the one before it
func DetectChanges(snapshotID int64, current, previous []models.DrugRecord) []models.ChangeRecord {
	if previous == nil {
		return nil // first run, no changes to report
	}

	// Build lookup maps keyed by (section, tab, acceptID)
	prevMap := make(map[string]*models.DrugRecord)
	for i := range previous {
		key := recordKey(&previous[i])
		prevMap[key] = &previous[i]
	}

	currMap := make(map[string]bool)
	var changes []models.ChangeRecord
	var changeID int64 = 1

	for i := range current {
		key := recordKey(&current[i])
		currMap[key] = true

		prev, exists := prevMap[key]
		if !exists {
			// New record
			changes = append(changes, models.ChangeRecord{
				ID:         changeID,
				SnapshotID: snapshotID,
				Section:    current[i].Section,
				Tab:        current[i].Tab,
				AcceptID:   current[i].AcceptID,
				DrugName:   current[i].DrugName,
				Company:    current[i].Company,
				ChangeType: "added",
			})
			changeID++
		} else if prev.RecordHash != current[i].RecordHash {
			// Modified record
			changes = append(changes, models.ChangeRecord{
				ID:         changeID,
				SnapshotID: snapshotID,
				Section:    current[i].Section,
				Tab:        current[i].Tab,
				AcceptID:   current[i].AcceptID,
				DrugName:   current[i].DrugName,
				Company:    current[i].Company,
				ChangeType: "modified",
			})
			changeID++
		}
	}

	// Find deleted records
	for key, prev := range prevMap {
		if !currMap[key] {
			changes = append(changes, models.ChangeRecord{
				ID:         changeID,
				SnapshotID: snapshotID,
				Section:    prev.Section,
				Tab:        prev.Tab,
				AcceptID:   prev.AcceptID,
				DrugName:   prev.DrugName,
				Company:    prev.Company,
				ChangeType: "deleted",
			})
			changeID++
		}
	}

	return changes
}

func recordKey(r *models.DrugRecord) string {
	return r.Section + "|" + r.Tab + "|" + r.AcceptID
}
