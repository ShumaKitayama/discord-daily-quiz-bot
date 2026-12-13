// Command seed-questions validates and uploads JSON question files into Firestore.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"cloud.google.com/go/firestore"

	"discord-daily-quiz-bot/internal/store"
)

func main() {
	dir := flag.String("dir", "questions", "directory containing question JSON files")
	dryRun := flag.Bool("dry-run", false, "validate only without writing to Firestore")
	flag.Parse()

	questions, err := loadAndValidate(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "validation error:", err)
		os.Exit(1)
	}
	fmt.Printf("validated %d questions\n", len(questions))
	if *dryRun {
		return
	}

	projectID := os.Getenv("GOOGLE_CLOUD_PROJECT")
	if projectID == "" {
		fmt.Fprintln(os.Stderr, "GOOGLE_CLOUD_PROJECT is required")
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	client, err := firestore.NewClient(ctx, projectID)
	if err != nil {
		fmt.Fprintln(os.Stderr, "firestore client:", err)
		os.Exit(1)
	}
	defer client.Close()

	st := store.NewFirestore(client)
	now := time.Now().UTC()
	for _, q := range questions {
		q.UpdatedAt = now
		if err := st.UpsertQuestion(ctx, q); err != nil {
			fmt.Fprintf(os.Stderr, "upsert %s: %v\n", q.ID, err)
			os.Exit(1)
		}
	}
	fmt.Printf("uploaded %d questions to project %s\n", len(questions), projectID)
}

func loadAndValidate(dir string) ([]store.Question, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no json files in %s", dir)
	}
	seen := map[string]bool{}
	var all []store.Question
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", f, err)
		}
		var list []store.Question
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, fmt.Errorf("parse %s: %w", f, err)
		}
		for _, q := range list {
			if q.ID == "" || seen[q.ID] {
				return nil, fmt.Errorf("%s: invalid or duplicate id %q", f, q.ID)
			}
			seen[q.ID] = true
			if q.Category != store.CategoryCommon && q.Category != store.CategoryJapanese && q.Category != store.CategoryMath {
				return nil, fmt.Errorf("%s: invalid category %q", q.ID, q.Category)
			}
			if q.Prompt == "" || len([]rune(q.Prompt)) > 1000 {
				return nil, fmt.Errorf("%s: invalid prompt length", q.ID)
			}
			if len(q.Choices) != 4 {
				return nil, fmt.Errorf("%s: must have 4 choices", q.ID)
			}
			cset := map[string]bool{}
			for _, c := range q.Choices {
				if c == "" || cset[c] {
					return nil, fmt.Errorf("%s: empty or duplicate choice %q", q.ID, c)
				}
				cset[c] = true
			}
			if q.CorrectIndex < 0 || q.CorrectIndex > 3 {
				return nil, fmt.Errorf("%s: invalid correct_index %d", q.ID, q.CorrectIndex)
			}
			if q.Explanation == "" {
				return nil, fmt.Errorf("%s: explanation required", q.ID)
			}
			all = append(all, q)
		}
	}
	return all, nil
}
