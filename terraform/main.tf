data "google_project" "current" {
  project_id = var.project_id
}

# 1. Cloud Build / Cloud Run source staging bucket (single-region us-central1 for GCS Always Free)
# trivy:ignore:AVD-GCP-0066 Cloud KMS CMEK is a paid service and intentionally omitted to stay within GCP Always Free tier (Google-managed encryption is enabled by default).
# trivy:ignore:AVD-GCP-0078 Ephemeral 7-day Cloud Build staging bucket; object versioning would retain old tarballs against the 5 GB Always Free cap.
resource "google_storage_bucket" "cloudbuild_staging" {
  name                        = "run-sources-${var.project_id}-${var.region}"
  location                    = upper(var.region)
  storage_class               = "STANDARD"
  uniform_bucket_level_access = true

  labels = {
    used-by = "cloudrun"
  }

  cors {
    method = ["GET"]
    origin = [
      "https://*.cloud.google.com",
      "https://*.corp.google.com",
      "https://*.corp.google.com:*",
      "https://*.cloud.google",
      "https://*.byoid.goog",
    ]
  }

  soft_delete_policy {
    retention_duration_seconds = 604800
  }

  lifecycle_rule {
    condition {
      age = 7
    }
    action {
      type = "Delete"
    }
  }
}

# 2. Artifact Registry repository for Cloud Run container images (capped to latest tagged image)
resource "google_artifact_registry_repository" "cloud_run_source_deploy" {
  location               = var.region
  repository_id          = "cloud-run-source-deploy"
  description            = "Cloud Run Source Deployments"
  format                 = "DOCKER"
  cleanup_policy_dry_run = false

  cleanup_policies {
    id     = "delete-untagged"
    action = "DELETE"
    condition {
      tag_state  = "UNTAGGED"
      older_than = "86400s"
    }
  }

  cleanup_policies {
    id     = "keep-latest-tagged"
    action = "KEEP"
    most_recent_versions {
      keep_count = 1
    }
  }
}

# 3. Firestore (default) database co-located in us-central1 (Always Free eligible, zero cross-region egress)
resource "google_firestore_database" "default" {
  project     = var.project_id
  name        = "(default)"
  location_id = var.region
  type        = "FIRESTORE_NATIVE"

  lifecycle {
    prevent_destroy = true
  }
}

# 4. Cloud Run v2 service for the web admin portal
resource "google_cloud_run_v2_service" "kids_theater_admin" {
  name                 = "kids-theater-admin"
  location             = var.region
  ingress              = "INGRESS_TRAFFIC_ALL"
  invoker_iam_disabled = true

  scaling {
    min_instance_count = 0
  }

  template {
    service_account                  = "${data.google_project.current.number}-compute@developer.gserviceaccount.com"
    timeout                          = "300s"
    max_instance_request_concurrency = 80

    scaling {
      max_instance_count = 1
    }

    containers {
      image = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.cloud_run_source_deploy.repository_id}/kids-theater-admin:latest"

      ports {
        name           = "http1"
        container_port = 8080
      }

      resources {
        limits = {
          cpu    = "1000m"
          memory = "512Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = false
      }

      env {
        name  = "FIRESTORE_PROJECT_ID"
        value = var.project_id
      }

      dynamic "env" {
        for_each = var.access_token != "" ? [var.access_token] : []
        content {
          name  = "ACCESS_TOKEN"
          value = env.value
        }
      }

      dynamic "env" {
        for_each = var.device_ua != "" ? [var.device_ua] : []
        content {
          name  = "DEVICE_UA"
          value = env.value
        }
      }

      dynamic "env" {
        for_each = var.youtube_api_key != "" ? [var.youtube_api_key] : []
        content {
          name  = "YOUTUBE_API_KEY"
          value = env.value
        }
      }

      startup_probe {
        failure_threshold = 1
        period_seconds    = 240
        timeout_seconds   = 240
        tcp_socket {
          port = 8080
        }
      }
    }
  }

  lifecycle {
    ignore_changes = [
      client,
      client_version,
      template[0].annotations,
      template[0].labels,
    ]
  }

  depends_on = [
    google_artifact_registry_repository.cloud_run_source_deploy,
    google_firestore_database.default,
  ]
}
