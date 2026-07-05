package cde

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"drug_tool/internal/models"
)

// Client handles WAF session management for CDE API
type Client struct {
	httpClient   *http.Client
	baseURL      string
	referer      string
	userAgent    string
	KnownRecords map[string]string
}

// NewClient creates a new CDE API client with WAF session handling
func NewClient() *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
			Jar:     jar,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return fmt.Errorf("too many redirects")
				}
				return nil
			},
		},
		baseURL:   "https://www.cde.org.cn",
		referer:   "https://www.cde.org.cn/main/xxgk/listpage/4b5255eb0a84820cef4ca3e8b6bbe20c",
		userAgent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/150.0.0.0 Safari/537.36",
	}
}

// InitSession performs the initial GET to obtain WAF cookies
func (c *Client) InitSession() error {
	req, err := http.NewRequest("GET", c.baseURL+"/main/xxgk/listpage/4b5255eb0a84820cef4ca3e8b6bbe20c", nil)
	if err != nil {
		return fmt.Errorf("create session request: %w", err)
	}
	c.setHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("init session request: %w", err)
	}
	defer resp.Body.Close()
	
	// The first request returns 202 with WAF challenge and sets cookies
	// We need the cookies for subsequent requests
	io.Copy(io.Discard, resp.Body)
	
	// Wait for WAF challenge interval
	time.Sleep(2 * time.Second)
	
	return nil
}

// PostJSON sends a POST request with form data and returns the response body
func (c *Client) PostJSON(apiPath string, params map[string]string) ([]byte, error) {
	formData := url.Values{}
	for k, v := range params {
		formData.Set(k, v)
	}

	req, err := http.NewRequest("POST", c.baseURL+apiPath, strings.NewReader(formData.Encode()))
	if err != nil {
		return nil, fmt.Errorf("create post request: %w", err)
	}
	
	c.setHeaders(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("Accept", "application/json, text/javascript, */*; q=0.01")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Origin", c.baseURL)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("post request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	// If WAF rejected, re-init session and retry once
	if resp.StatusCode == 202 {
		time.Sleep(2 * time.Second)
		if err := c.InitSession(); err != nil {
			return nil, fmt.Errorf("re-init session: %w", err)
		}
		// Retry with fresh session
		return c.PostJSON(apiPath, params)
	}

	return body, nil
}

// FetchAllPages fetches all pages of a paginated API
func (c *Client) FetchAllPagesSmall(apiPath string, baseParams map[string]string, pageSize int) ([][]byte, error) {
	var allResults [][]byte
	pageNum := 1
	totalRecords := 0

	for {
		params := make(map[string]string)
		for k, v := range baseParams {
			params[k] = v
		}
		params["pageSize"] = fmt.Sprintf("%d", pageSize)
		params["pageNum"] = fmt.Sprintf("%d", pageNum)

		body, err := c.PostJSON(apiPath, params)
		if err != nil {
			return allResults, fmt.Errorf("page %d: %w", pageNum, err)
		}

		allResults = append(allResults, body)

		totalCount := extractTotalRecords(body)
		totalPages := (totalCount + pageSize - 1) / pageSize
		if totalCount == 0 {
			break
		}
		totalRecords = totalCount

		if pageNum >= totalPages {
			break
		}
		pageNum++

		if pageNum%5 == 0 {
			time.Sleep(1 * time.Second)
		}
	}

	fmt.Printf("  Fetched %d pages, ~%d total records\n", pageNum, totalRecords)
	return allResults, nil
}
func (c *Client) FetchAllPagesWithSize(apiPath string, baseParams map[string]string, pageSize int) ([][]byte, error) {
	var allResults [][]byte
	pageNum := 1
	totalRecords := 0

	for {
		params := make(map[string]string)
		for k, v := range baseParams {
			params[k] = v
		}
		params["pageSize"] = fmt.Sprintf("%d", pageSize)
		params["pageNum"] = fmt.Sprintf("%d", pageNum)

		body, err := c.PostJSON(apiPath, params)
		if err != nil {
			return allResults, fmt.Errorf("page %d: %w", pageNum, err)
		}

		allResults = append(allResults, body)

		totalCount := extractTotalRecords(body)
		totalPages := (totalCount + pageSize - 1) / pageSize
		if totalCount == 0 {
			break
		}
		totalRecords = totalCount

		if pageNum >= totalPages {
			break
		}
		pageNum++

		if pageNum%10 == 0 {
			time.Sleep(1 * time.Second)
		}
	}

	fmt.Printf("  Fetched %d pages, ~%d total records\n", pageNum, totalRecords)
	return allResults, nil
}
func (c *Client) FetchAllPages(apiPath string, baseParams map[string]string) ([][]byte, error) {
	pageSize := 50 // Max page size for efficiency
	var allResults [][]byte
	pageNum := 1
	totalRecords := 0

	for {
		params := make(map[string]string)
		for k, v := range baseParams {
			params[k] = v
		}
		params["pageSize"] = fmt.Sprintf("%d", pageSize)
		params["pageNum"] = fmt.Sprintf("%d", pageNum)

		body, err := c.PostJSON(apiPath, params)
		if err != nil {
			return allResults, fmt.Errorf("page %d: %w", pageNum, err)
		}

		allResults = append(allResults, body)

		// Check if this is the last page
		totalCount := extractTotalRecords(body)
		totalPages := (totalCount + pageSize - 1) / pageSize
		if totalCount == 0 {
			break
		}
		totalRecords = totalCount

		if pageNum >= totalPages {
			break
		}
		pageNum++

		// Rate limiting - don't overwhelm the WAF
		if pageNum%5 == 0 {
			time.Sleep(2 * time.Second)
		}
	}

	fmt.Printf("  Fetched %d pages, ~%d total records\n", pageNum, totalRecords)
	return allResults, nil
}

// Set a common set of browser-like headers
func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Referer", c.referer)
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.8")
	req.Header.Set("DNT", "1")
	req.Header.Set("Connection", "keep-alive")
	req.Header.Set("Sec-Fetch-Dest", "empty")
	req.Header.Set("Sec-Fetch-Mode", "cors")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
}

// FetchNewPages fetches pages but stops early when all records on a page already exist.
// known: map[section+tab+acceptID] -> hash. Returns only new/changed records.
func (c *Client) FetchNewPages(apiPath string, baseParams map[string]string, known map[string]string, snapshotID int64, section, tab string, pageSize int) ([]models.DrugRecord, error) {
	var newRecords []models.DrugRecord
	pageNum := 1

	for {
		params := make(map[string]string)
		for k, v := range baseParams {
			params[k] = v
		}
		params["pageSize"] = fmt.Sprintf("%d", pageSize)
		params["pageNum"] = fmt.Sprintf("%d", pageNum)

		body, err := c.PostJSON(apiPath, params)
		if err != nil {
			return newRecords, fmt.Errorf("page %d: %w", pageNum, err)
		}

		records := parseRecords(body, snapshotID, section, tab)
		if len(records) == 0 {
			break // no more data
		}

		allKnown := true
		for _, r := range records {
			key := section + "|" + tab + "|" + r.AcceptID
			oldHash, exists := known[key]
			if !exists {
				allKnown = false
				newRecords = append(newRecords, r)
				continue
			}
			if oldHash != r.RecordHash {
				allKnown = false
				fmt.Printf("  ↻ Modified: %s (%s)\n", r.AcceptID, r.DrugName)
				newRecords = append(newRecords, r)
			}
		}

		fmt.Printf("  Page %d: %d records, allKnown=%v\n", pageNum, len(records), allKnown)
		if allKnown {
			fmt.Printf("  → Stopped early at page %d (all records exist in DB)\n", pageNum)
			break
		}

		pageNum++
		if pageNum%5 == 0 {
			time.Sleep(1 * time.Second)
		}
	}

	return newRecords, nil
}