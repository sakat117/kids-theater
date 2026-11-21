// Command migrate-to-firestore copies all videos and tag categories from
// BigQuery into Firestore. Both sources use the same Repository interface,
// so credentials are resolved exactly like the apps do (ADC, gcp-bq-key.json,
// gcloud, etc.).
//
// Usage:
//
//	go run ./scripts/migrate-to-firestore [-dry-run]
//
// Environment variables (all optional):
//
//	BQ_PROJECT_ID / BQ_DATASET_ID / BQ_CREDENTIALS_PATH  - BigQuery source
//	FIRESTORE_PROJECT_ID / FIRESTORE_CREDENTIALS_PATH    - Firestore target
//	FIRESTORE_EMULATOR_HOST                              - local emulator target
package main

import (
	"context"
	"flag"
	"log"
	"os"

	"kids-theater/web-app/repository"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	dryRun := flag.Bool("dry-run", false, "read from BigQuery and report counts without writing to Firestore")
	flag.Parse()

	ctx := context.Background()

	bqRepo, err := repository.NewBigQueryRepository(ctx,
		envOr("BQ_PROJECT_ID", "your-gcp-project-id"),
		envOr("BQ_DATASET_ID", "kids_theater"),
		os.Getenv("BQ_CREDENTIALS_PATH"))
	if err != nil {
		log.Fatalf("BigQuery init: %v", err)
	}
	defer bqRepo.Close()

	videos, err := bqRepo.GetVideos(ctx)
	if err != nil {
		log.Fatalf("BigQuery read videos: %v", err)
	}
	categories, err := bqRepo.GetTagCategories(ctx)
	if err != nil {
		log.Fatalf("BigQuery read tag categories: %v", err)
	}

	log.Printf("Source BigQuery: %d videos, %d tag categories", len(videos), len(categories))
	if *dryRun {
		log.Print("dry-run: nothing written to Firestore")
		return
	}

	fsRepo, err := repository.NewFirestoreRepository(ctx, "")
	if err != nil {
		log.Fatalf("Firestore init: %v", err)
	}
	defer fsRepo.Close()

	for i, v := range videos {
		if _, err := fsRepo.AddVideo(ctx, v); err != nil {
			log.Fatalf("Firestore write video %s (%d/%d): %v", v.ID, i+1, len(videos), err)
		}
	}
	for i, tc := range categories {
		if _, err := fsRepo.AddTagCategory(ctx, tc); err != nil {
			log.Fatalf("Firestore write tag category %s (%d/%d): %v", tc.Tag, i+1, len(categories), err)
		}
	}

	// Verify by reading back from Firestore.
	fsVideos, err := fsRepo.GetVideos(ctx)
	if err != nil {
		log.Fatalf("Firestore verify: %v", err)
	}
	fsCats, err := fsRepo.GetTagCategories(ctx)
	if err != nil {
		log.Fatalf("Firestore verify: %v", err)
	}

	log.Printf("Done. Firestore now holds %d videos, %d tag categories", len(fsVideos), len(fsCats))
	if len(fsVideos) != len(videos) || len(fsCats) != len(categories) {
		log.Fatalf("MISMATCH: BigQuery had %d/%d, Firestore has %d/%d",
			len(videos), len(categories), len(fsVideos), len(fsCats))
	}
}
