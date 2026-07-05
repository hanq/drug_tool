package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"drug_tool/internal/cde"
	"drug_tool/internal/db"
)

//go:embed templates/index.html
var templateFS embed.FS

var store *db.Store

func main() {
	dataDir := "./data"
	if d := os.Getenv("DATA_DIR"); d != "" {
		dataDir = d
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	store = db.NewStore(dataDir)

	// Parse embedded templates
	tmpl := template.Must(template.New("").Funcs(template.FuncMap{
		"add": func(a, b int) int { return a + b },
		"sub": func(a, b int) int { return a - b },
	}).ParseFS(templateFS, "templates/*.html"))

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		snapshots, _ := store.ListSnapshots()

		sf, err := store.LoadSnapshot(0)
		if err != nil {
			w.WriteHeader(404)
			fmt.Fprint(w, "No data yet. Run: go run cmd/crawl/main.go")
			return
		}

		changes, _ := store.LoadChanges(sf.Snapshot.ID)

		data := map[string]any{
			"Snapshots":   snapshots,
			"CurrentID":   sf.Snapshot.ID,
			"CurrentDate": sf.Snapshot.RunDate,
			"Changes":     changes,
			"TotalCount":  len(sf.Records),
			"Stats":       sf.Snapshot.Stats,
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		tmpl.ExecuteTemplate(w, "index.html", data)
	})

	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		snapshotID, _ := strconv.ParseInt(r.URL.Query().Get("snapshot"), 10, 64)
		keyword := strings.TrimSpace(r.URL.Query().Get("keyword"))
		section := r.URL.Query().Get("section")
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if page < 1 { page = 1 }
		pageSize, _ := strconv.Atoi(r.URL.Query().Get("page_size"))
		if pageSize < 1 || pageSize > 500 { pageSize = 50 }

		searchField := r.URL.Query().Get("search_field")
		if searchField == "" { searchField = "all" }
		acceptID := r.URL.Query().Get("accept_id")
		drugName := r.URL.Query().Get("drug_name")
		companyQ := r.URL.Query().Get("company")
		indicationQ := r.URL.Query().Get("indication")
		result, err := store.SearchMulti(snapshotID, keyword, section, searchField, acceptID, drugName, companyQ, indicationQ, page, pageSize)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(result)
	})

	mux.HandleFunc("/api/snapshots", func(w http.ResponseWriter, r *http.Request) {
		snapshots, err := store.ListSnapshots()
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(snapshots)
	})

	mux.HandleFunc("/api/changes", func(w http.ResponseWriter, r *http.Request) {
		snapshotID, _ := strconv.ParseInt(r.URL.Query().Get("snapshot"), 10, 64)
		if snapshotID == 0 {
			sf, _ := store.LoadSnapshot(0)
			if sf != nil { snapshotID = sf.Snapshot.ID }
		}
		changes, _ := store.LoadChanges(snapshotID)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(changes)
	})
	// On-demand detail API
	mux.HandleFunc("/api/record/detail", func(w http.ResponseWriter, r *http.Request) {
		section := r.URL.Query().Get("section")
		codeID := r.URL.Query().Get("code_id")
		if section == "" || codeID == "" {
			http.Error(w, "section and code_id required", 400)
			return
		}

		cachePath := filepath.Join(dataDir, "details", section+"_"+codeID+".json")
		if data, err := os.ReadFile(cachePath); err == nil {
			w.Header().Set("Content-Type", "application/json")
			w.Write(data)
			return
		}

		var apiPath, paramKey string
		switch section {
		case "breakthrough":
			apiPath = "/main/breakthrough/getBreakthroughInfo"
			paramKey = "bcnidCODE"
		case "priority_review":
			apiPath = "/main/priority/getPriorityApprovalInfo"
			paramKey = "pridCODE"
		default:
			http.Error(w, "section not supported", 400)
			return
		}

		client := cde.NewClient()
		if err := client.InitSession(); err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		body, err := client.PostJSON(apiPath, map[string]string{paramKey: codeID})
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}

		os.MkdirAll(filepath.Join(dataDir, "details"), 0755)
		os.WriteFile(cachePath, body, 0644)

		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	})

	addr := ":" + port
	fmt.Printf("\n  CDE Drug Data Browser\n")
	fmt.Printf("  Open: http://localhost%s\n", addr)
	fmt.Printf("  Press Ctrl+C to stop\n\n")
	log.Fatal(http.ListenAndServe(addr, mux))
}
