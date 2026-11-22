output "cloud_run_url" {
  description = "Public URL of the kids-theater-admin Cloud Run service"
  value       = google_cloud_run_v2_service.kids_theater_admin.uri
}

output "artifact_registry_repo" {
  description = "Artifact Registry repository URI"
  value       = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.cloud_run_source_deploy.repository_id}"
}

output "cloudbuild_staging_bucket" {
  description = "GCS bucket for Cloud Build source staging"
  value       = google_storage_bucket.cloudbuild_staging.url
}
