package models

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"time"
)

// Snapshot represents one crawl run
type Snapshot struct {
	ID        int64     `json:"id"`
	RunDate   string    `json:"run_date"` // YYYY-MM-DD
	StartTime time.Time `json:"start_time"`
	EndTime   time.Time `json:"end_time,omitempty"`
	Status    string    `json:"status"` // running, completed, failed
	Stats     CrawlStats `json:"stats"`
}

type CrawlStats struct {
	ClinicalTrial     int `json:"clinical_trial"`
	BreakthroughPub   int `json:"breakthrough_pub"`
	BreakthroughList  int `json:"breakthrough_list"`
	PriorityPlan      int `json:"priority_plan"`
	PriorityIncluded  int `json:"priority_included"`
	Acceptance        int `json:"acceptance"`
	UnderReview       int `json:"under_review"`
	TotalAdded        int `json:"total_added"`
	TotalDeleted      int `json:"total_deleted"`
	TotalModified     int `json:"total_modified"`
}

// DrugRecord is a unified record for all CDE sections
type DrugRecord struct {
	ID            int64  `json:"id"`
	SnapshotID    int64  `json:"snapshot_id"`
	Section       string `json:"section"`       // clinical_trial, breakthrough, priority_review, acceptance
	Tab           string `json:"tab"`            // tab1, tab2, tab3
	
	AcceptID      string `json:"accept_id"`      // 受理号
	DrugName      string `json:"drug_name"`      // 药品名称
	Company       string `json:"company"`        // 申请人
	Indication    string `json:"indication"`     // 适应症
	RegisterKind  string `json:"register_kind"`  // 注册分类
	DrugType      string `json:"drug_type"`      // 药品类型
	ApplyType     string `json:"apply_type"`     // 申请类型
	NoticeDate    string `json:"notice_date"`    // 公示日期
	EndNoticeDate string `json:"end_notice_date"` // 公示截止日期
	ApplyDate     string `json:"apply_date"`     // 申请日期
	CreateDate    string `json:"create_date"`    // 创建日期
	RareDisease   string `json:"rare_disease"`   // 罕见病用药
	NoticeType    int    `json:"notice_type"`    // 公示类型
	CodeID        string `json:"code_id"`        // 业务ID
	
	// Detail fields (from detail API)
	NoticeReason  string `json:"notice_reason"`  // 公示理由
	DosageForm    string `json:"dosage_form"`    // 剂型
	Dosecn        string `json:"dosecn"`         // 给药方式
	PaidNumber    int    `json:"paid_number"`    // 数字ID

	RecordHash    string `json:"record_hash"`    // SHA256 for change detection
	CreatedAt     string `json:"created_at"`
}

// ChangeRecord tracks changes between snapshots
type ChangeRecord struct {
	ID         int64  `json:"id"`
	SnapshotID int64  `json:"snapshot_id"`
	Section    string `json:"section"`
	Tab        string `json:"tab"`
	AcceptID   string `json:"accept_id"`
	DrugName   string `json:"drug_name"`
	Company    string `json:"company"`
	ChangeType string `json:"change_type"` // added, deleted, modified
}

// ComputeHash creates a SHA256 hash of relevant fields for change detection
func (r *DrugRecord) ComputeHash() string {
	data := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%d|%s|%s",
		r.AcceptID, r.DrugName, r.Company, r.Indication,
		r.RegisterKind, r.DrugType, r.ApplyType,
		r.NoticeDate, r.EndNoticeDate, r.ApplyDate, r.CreateDate,
		r.RareDisease, r.NoticeType, r.CodeID, r.NoticeReason)
	h := sha256.Sum256([]byte(data))
	return fmt.Sprintf("%x", h[:8]) // first 8 bytes = 16 hex chars, enough for diff
}

// SnapshotFile stores all data for one crawl run
type SnapshotFile struct {
	Snapshot Snapshot     `json:"snapshot"`
	Records  []DrugRecord `json:"records"`
}

// SearchQuery for the web UI
type SearchQuery struct {
	Keyword     string `json:"keyword"`
	SearchField string `json:"search_field"` // all, drug_name, company, indication, accept_id
	Section     string `json:"section"`      // filter by section
	Snapshot    int64  `json:"snapshot"`     // which snapshot, 0 = latest
	Page        int    `json:"page"`
	PageSize    int    `json:"page_size"`
}

// SearchResult for the web UI
type SearchResult struct {
	Records       []DrugRecord  `json:"records"`
	Total         int           `json:"total"`
	Page          int           `json:"page"`
	PageSize      int           `json:"page_size"`
	SnapshotID    int64         `json:"snapshot_id"`
	SnapshotDate  string        `json:"snapshot_date"`
	Changes       []ChangeRecord `json:"changes,omitempty"`
	HasChanges    bool           `json:"has_changes"`
}

// Serialize/Deserialize helpers
func (s *SnapshotFile) ToJSON() ([]byte, error) {
	return json.MarshalIndent(s, "", "  ")
}

func SnapshotFileFromJSON(data []byte) (*SnapshotFile, error) {
	var sf SnapshotFile
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, err
	}
	return &sf, nil
}
