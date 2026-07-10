-- BigQuery DDL for kids_theater dataset
-- Created: $(date -I)
-- Run: bq query --project_id=your-gcp-project-id --nouse_legacy_sql "$(cat ddl.sql)"

-- Dataset: kids_theater (asia-northeast1)
-- CREATE SCHEMA IF NOT EXISTS kids_theater
--   OPTIONS(location='asia-northeast1');

CREATE TABLE IF NOT EXISTS kids_theater.videos (
  video_id STRING NOT NULL OPTIONS(description='YouTube video ID (11 chars)'),
  title STRING NOT NULL OPTIONS(description='Video title'),
  tags ARRAY<STRING> OPTIONS(description='Tags array'),
  created_at TIMESTAMP NOT NULL OPTIONS(description='Creation timestamp')
);

CREATE TABLE IF NOT EXISTS kids_theater.tag_categories (
  tag STRING NOT NULL OPTIONS(description='Tag name'),
  category STRING NOT NULL OPTIONS(description='Category name')
);
