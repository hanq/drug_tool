package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"drug_tool/internal/cde"
	"drug_tool/internal/db"
	"drug_tool/internal/differ"
	"drug_tool/internal/models"
)

var (
	dataDir  string
	autoCrawl bool
)

func main() {
	flag.StringVar(&dataDir, "data", "./data", "data directory")
	flag.BoolVar(&autoCrawl, "auto", false, "auto mode (non-interactive)")
	flag.Parse()

	store := db.NewStore(dataDir)

	// Check if today's snapshot already exists
	today := time.Now().Format("2006-01-02")
	snapshots, _ := store.ListSnapshots()
	if len(snapshots) > 0 && snapshots[0].RunDate == today {
		// Check if it's completed
		if snapshots[0].Status == "completed" {
			fmt.Printf("Today (%s) snapshot already exists and completed. Run with --force to re-crawl.\n", today)
			if !autoCrawl {
				fmt.Print("Override? (y/N): ")
				var resp string
				fmt.Scanln(&resp)
				if resp != "y" && resp != "Y" {
					fmt.Println("Skipping.")
					os.Exit(0)
				}
			} else {
				os.Exit(0)
			}
		}
	}

	fmt.Println("=== CDE Drug Data Crawler ===")
	fmt.Printf("Date: %s\n", today)
	fmt.Println()

	knownRecords := make(map[string]string)
	// Initialize
	client := cde.NewClient()
	client.KnownRecords = knownRecords
	fmt.Println("Initializing WAF session...")
	if err := client.InitSession(); err != nil {
		fmt.Fprintf(os.Stderr, "Session init failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Session established.")
	fmt.Println()

	// Create snapshot
	snapshotID := store.GetNextSnapshotID()
	snapshot := &models.Snapshot{
		ID:        snapshotID,
		RunDate:   today,
		StartTime: time.Now(),
		Status:    "running",
	}

	// Save incrementally after each section
	var allRecords []models.DrugRecord

	saveProgress := func() {
		snapshot.EndTime = time.Now()
		snapshot.Status = "partial"
		if err := store.SaveSnapshot(snapshot, allRecords); err != nil {
			fmt.Fprintf(os.Stderr, "Error saving progress: %v\n", err)
		}
	}

	// Crawl each section
	records, err := client.CrawlClinicalTrials(snapshotID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error clinical trials: %v\n", err)
	} else {
		allRecords = append(allRecords, records...)
		snapshot.Stats.ClinicalTrial = len(records)
		saveProgress()
		fmt.Printf("  → Saved %d records so far\n", len(allRecords))
	}

	records, err = client.CrawlBreakthrough(snapshotID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error breakthrough: %v\n", err)
	} else {
		allRecords = append(allRecords, records...)
		for _, r := range records {
			if r.Tab == "tab1" { snapshot.Stats.BreakthroughPub++ }
			if r.Tab == "tab2" { snapshot.Stats.BreakthroughList++ }
		}
		saveProgress()
		fmt.Printf("  → Saved %d records so far\n", len(allRecords))
	}

	records, err = client.CrawlPriorityReview(snapshotID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error priority review: %v\n", err)
	} else {
		allRecords = append(allRecords, records...)
		for _, r := range records {
			if r.Tab == "tab1" { snapshot.Stats.PriorityPlan++ }
			if r.Tab == "tab2" { snapshot.Stats.PriorityIncluded++ }
		}
		saveProgress()
		fmt.Printf("  → Saved %d records so far\n", len(allRecords))
	}

	records, err = client.CrawlAcceptance(snapshotID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error acceptance: %v\n", err)
	} else {
		allRecords = append(allRecords, records...)
		for _, r := range records {
			if r.Tab == "tab1" { snapshot.Stats.Acceptance++ }
			if r.Tab == "tab2" { snapshot.Stats.UnderReview++ }
		}
		saveProgress()
		fmt.Printf("  → Saved %d records so far\n", len(allRecords))
	}

	fmt.Println()
	fmt.Printf("Total records: %d\n", len(allRecords))

		// Fetch details for breakthrough and priority records (parallel, 3 concurrent)
	fmt.Println()
	fmt.Println("Fetching detail data...")
	allRecords, err = client.FetchDetails(snapshotID, allRecords)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error fetching details: %v\n", err)
	}
	saveProgress()
// Run change detection
	if len(snapshots) > 0 {
		prevID := snapshots[0].ID
		prevSF, err := store.LoadSnapshot(prevID)
		if err == nil {
			changes := differ.DetectChanges(snapshotID, allRecords, prevSF.Records)
			for _, c := range changes {
				switch c.ChangeType {
				case "added":   snapshot.Stats.TotalAdded++
				case "deleted":  snapshot.Stats.TotalDeleted++
				case "modified": snapshot.Stats.TotalModified++
				}
			}
			if err := store.SaveChanges(snapshotID, changes); err != nil {
				fmt.Fprintf(os.Stderr, "Error saving changes: %v\n", err)
			}
			fmt.Printf("Changes from previous: +%d added, -%d deleted, ~%d modified\n",
				snapshot.Stats.TotalAdded, snapshot.Stats.TotalDeleted, snapshot.Stats.TotalModified)
		}
	} else {
		fmt.Println("First run - no previous snapshot to compare.")
	}

	// Finalize snapshot
	snapshot.EndTime = time.Now()
	snapshot.Status = "completed"
	if err := store.SaveSnapshot(snapshot, allRecords); err != nil {
		fmt.Fprintf(os.Stderr, "Error saving snapshot: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\nSnapshot #%d saved successfully.\n", snapshotID)
	fmt.Printf("Duration: %v\n", snapshot.EndTime.Sub(snapshot.StartTime))
	fmt.Printf("Data: %s\n", filepath.Join(dataDir, "snapshots", fmt.Sprintf("snapshot_%d.json", snapshotID)))
}
