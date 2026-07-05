package cde

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"drug_tool/internal/models"
)

// CDE API response structures
type cdeResponse struct {
	Code int `json:"code"`
	Msg  string      `json:"msg"`
	Data *cdeData    `json:"data"`
}

type cdeData struct {
	Records []map[string]any `json:"records"`
	Total   int              `json:"total"`
	Pages   int              `json:"pages"`
}

// extractTotalRecords parses total from JSON response bytes
func extractTotalRecords(body []byte) int {
	re := regexp.MustCompile(`"total"\s*:\s*(\d+)`)
	match := re.FindSubmatch(body)
	if len(match) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(string(match[1]))
	return n
}

// parseRecords parses CDE JSON response into DrugRecords
func parseRecords(body []byte, snapshotID int64, section, tab string) []models.DrugRecord {
	var resp cdeResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil
	}
	if resp.Code != 200 || resp.Data == nil {
		return nil
	}

	var records []models.DrugRecord
	now := time.Now().Format(time.RFC3339)

	for i, item := range resp.Data.Records {
		r := models.DrugRecord{
			ID:         int64(i + 1),
			SnapshotID: snapshotID,
			Section:    section,
			Tab:        tab,
			CreatedAt:  now,
		}

		// Extract fields dynamically from the JSON map
		r.AcceptID = getStr(item, "acceptid")
		r.DrugName = getStr(item, "drgnamecn")
		r.Company = getStr(item, "companys")
		if r.Company == "" {
			r.Company = getStr(item, "company")
		}
		r.Indication = getStr(item, "lcmsxkIndication")
		if r.Indication == "" {
			r.Indication = getStr(item, "instruction")
		}
		r.RegisterKind = getStr(item, "lcmsxkRegisterkind")
		if r.RegisterKind == "" {
			r.RegisterKind = getStr(item, "registerkind")
		}
		r.DrugType = getStr(item, "drugtype")
		r.ApplyType = getStr(item, "applytype")
		r.NoticeDate = getStr(item, "noticeDate")
		r.EndNoticeDate = getStr(item, "endNoticeDate")
		r.ApplyDate = getStr(item, "applyDate")
		r.CreateDate = getStr(item, "createdate")
		r.RareDisease = getStr(item, "rareDiseaseDrug")
		r.NoticeType = getInt(item, "noticeType")
		r.CodeID = getStr(item, "nidCODE")
		if r.CodeID == "" {
			r.CodeID = getStr(item, "bcnidCODE")
		}
		if r.CodeID == "" {
			r.CodeID = getStr(item, "pridCODE")
		}
		if r.CodeID == "" {
			r.CodeID = getStr(item, "acceptidCODE")
		}

		r.RecordHash = r.ComputeHash()
		records = append(records, r)
	}
	return records
}

func getStr(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	return fmt.Sprintf("%v", v)
}

func getInt(m map[string]any, key string) int {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch val := v.(type) {
	case float64:
		return int(val)
	case int:
		return val
	case string:
		n, _ := strconv.Atoi(val)
		return n
	}
	return 0
}

// ---------- Crawl Functions ----------

// CrawlClinicalTrials fetches 临床试验默示许可 (all pages)
func (c *Client) CrawlClinicalTrials(snapshotID int64) ([]models.DrugRecord, error) {
	fmt.Println("  Crawling 临床试验默示许可...")
	bodies, err := c.FetchAllPages("/main/xxgk/getCliniCalList", map[string]string{"condition": ""})
	if err != nil {
		return nil, fmt.Errorf("clinical trials: %w", err)
	}
	var all []models.DrugRecord
	for _, body := range bodies {
		records := parseRecords(body, snapshotID, "clinical_trial", "tab1")
		all = append(all, records...)
	}
	fmt.Printf("  → %d records\n", len(all))
	return all, nil
}

// CrawlBreakthrough fetches 突破性治疗公示 tab1 & tab2
func (c *Client) CrawlBreakthrough(snapshotID int64) ([]models.DrugRecord, error) {
	var all []models.DrugRecord
	
	fmt.Println("  Crawling 突破性治疗公示 tab1 (拟突破性治疗品种)...")
	bodies, err := c.FetchAllPages("/main/breakthrough/getBreakthroughCureList", map[string]string{
		"noticeType": "0", "acceptid": "", "drugname": "", "company": "",
	})
	if err != nil {
		return nil, fmt.Errorf("breakthrough tab1: %w", err)
	}
	for _, body := range bodies {
		records := parseRecords(body, snapshotID, "breakthrough", "tab1")
		all = append(all, records...)
	}
	fmt.Printf("  → tab1: %d records\n", len(all))

	fmt.Println("  Crawling 突破性治疗公示 tab2 (纳入突破性治疗品种名单)...")
	bodies2, err := c.FetchAllPages("/main/breakthrough/getBreakthroughCureList", map[string]string{
		"noticeType": "1", "acceptid": "", "drugname": "", "company": "",
	})
	if err != nil {
		return nil, fmt.Errorf("breakthrough tab2: %w", err)
	}
	for _, body := range bodies2 {
		records := parseRecords(body, snapshotID, "breakthrough", "tab2")
		all = append(all, records...)
	}
	fmt.Printf("  → tab2: %d records\n", len(all)-len(bodies))

	return all, nil
}

// CrawlPriorityReview fetches 优先评审公示 tab1 & tab2
func (c *Client) CrawlPriorityReview(snapshotID int64) ([]models.DrugRecord, error) {
	var all []models.DrugRecord

	fmt.Println("  Crawling 优先评审公示 tab1 (拟优先审评品种公示)...")
	bodies, err := c.FetchAllPages("/main/priority/getPriorityApprovalList", map[string]string{
		"noticeType": "1", "acceptid": "", "drugname": "", "company": "",
	})
	if err != nil {
		return nil, fmt.Errorf("priority tab1: %w", err)
	}
	for _, body := range bodies {
		records := parseRecords(body, snapshotID, "priority_review", "tab1")
		all = append(all, records...)
	}
	fmt.Printf("  → tab1: %d records\n", len(all))

	fmt.Println("  Crawling 优先评审公示 tab2 (纳入优先审评品种名单)...")
	bodies2, err := c.FetchAllPages("/main/priority/getPriorityApprovalList", map[string]string{
		"noticeType": "2", "acceptid": "", "drugname": "", "company": "",
	})
	if err != nil {
		return nil, fmt.Errorf("priority tab2: %w", err)
	}
	for _, body := range bodies2 {
		records := parseRecords(body, snapshotID, "priority_review", "tab2")
		all = append(all, records...)
	}
	fmt.Printf("  → tab2: %d records\n", len(all)-len(bodies))

	return all, nil
}

// CrawlAcceptance fetches 受理品种信息 tab1 & tab2 
func (c *Client) CrawlAcceptance(snapshotID int64) ([]models.DrugRecord, error) {
	var all []models.DrugRecord

	fmt.Println("  Crawling 受理品种信息 tab1 (受理品种目录浏览)...")
	bodies, err := c.FetchAllPagesWithSize("/main/xxgk/getMenuListHc", map[string]string{
		"statenow": "0", "year": fmt.Sprintf("%d", time.Now().Year()),
		"drugtype": "", "applytype": "", "acceptid": "", "drugname": "", "company": "",
	}, 50)
	if err != nil {
		return nil, fmt.Errorf("acceptance tab1: %w", err)
	}
	for _, body := range bodies {
		records := parseRecords(body, snapshotID, "acceptance", "tab1")
		all = append(all, records...)
	}
	fmt.Printf("  → tab1: %d records\n", len(all))

	fmt.Println("  Crawling 受理品种信息 tab2 (在审品种目录浏览)...")
	bodies2, err := c.FetchAllPagesWithSize("/main/xxgk/getMenuListHc", map[string]string{
		"statenow": "1", "year": fmt.Sprintf("%d", time.Now().Year()),
		"drugtype": "", "applytype": "", "acceptid": "", "drugname": "", "company": "",
	}, 50)
	if err != nil {
		return nil, fmt.Errorf("acceptance tab2: %w", err)
	}
	for _, body := range bodies2 {
		records := parseRecords(body, snapshotID, "acceptance", "tab2")
		all = append(all, records...)
	}
	fmt.Printf("  → tab2: %d records\n", len(all)-len(bodies))

	return all, nil
}

// helper to clean up acceptID strings
func cleanAcceptID(s string) string {
	return strings.TrimSpace(s)
}

// FetchDetails fetches detail data for breakthrough and priority records


func (c *Client) FetchDetails(snapshotID int64, records []models.DrugRecord) ([]models.DrugRecord, error) {
	var btRecords, priRecords []int
	for i, r := range records {
		if r.CodeID == "" { continue }
		if r.Section == "breakthrough" { btRecords = append(btRecords, i) }
		if r.Section == "priority_review" { priRecords = append(priRecords, i) }
	}
	fmt.Printf("  Fetching %d breakthrough + %d priority details...\n", len(btRecords), len(priRecords))
	total := len(btRecords) + len(priRecords)
	if total == 0 { return records, nil }

	sem := make(chan struct{}, 3)
	done := make(chan error, total)
	
	for _, idx := range btRecords {
		go func(i int) {
			sem <- struct{}{}
			body, err := c.PostJSON("/main/breakthrough/getBreakthroughInfo", map[string]string{"bcnidCODE": records[i].CodeID})
			<-sem
			if err == nil { mergeDetail(body, &records[i]) }
			done <- err
		}(idx)
	}
	for _, idx := range priRecords {
		go func(i int) {
			sem <- struct{}{}
			body, err := c.PostJSON("/main/priority/getPriorityApprovalInfo", map[string]string{"pridCODE": records[i].CodeID})
			<-sem
			if err == nil { mergeDetail(body, &records[i]) }
			done <- err
		}(idx)
	}
	for i := 0; i < total; i++ { <-done }
	fmt.Printf("  Details: %d fetched\n", total)
	return records, nil
}

func mergeDetail(body []byte, r *models.DrugRecord) {
	var resp struct {
		Code int `json:"code"`
		Data struct {
			Instruction  string `json:"instruction"`
			NoticeReason string `json:"noticeReason"`
			Formcn       string `json:"formcn"`
			Dosecn       string `json:"dosecn"`
			Paid         float64 `json:"paid"`
			Drugtype     string `json:"drugtype"`
			Registerkind string `json:"registerkind"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil || resp.Code != 200 { return }
	d := resp.Data
	if r.Indication == "" && d.Instruction != "" { r.Indication = d.Instruction }
	if r.NoticeReason == "" && d.NoticeReason != "" { r.NoticeReason = d.NoticeReason }
	if r.DosageForm == "" && d.Formcn != "" { r.DosageForm = d.Formcn }
	if r.Dosecn == "" && d.Dosecn != "" { r.Dosecn = d.Dosecn }
	if d.Paid > 0 { r.PaidNumber = int(d.Paid) }
	if r.DrugType == "" && d.Drugtype != "" { r.DrugType = d.Drugtype }
	if r.RegisterKind == "" && d.Registerkind != "" { r.RegisterKind = d.Registerkind }
	r.RecordHash = r.ComputeHash()
}
