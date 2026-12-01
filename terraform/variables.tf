variable "project_id" {
  description = "GCP Project ID"
  type        = string
  default     = "your-gcp-project-id"
}

variable "region" {
  description = "Primary GCP region (locked to us-central1 for Always Free tier)"
  type        = string
  default     = "us-central1"

  validation {
    condition     = contains(["us-central1", "us-east1", "us-west1"], var.region)
    error_message = "Region must be one of the GCP Always Free single-region US locations (us-central1, us-east1, us-west1)."
  }
}

variable "access_token" {
  description = "Device-lock access token for kids-theater-admin (keep out of git)"
  type        = string
  sensitive   = true
  default     = ""
}

variable "device_ua" {
  description = "Optional User-Agent substring pinned by deviceLock middleware"
  type        = string
  default     = "iPhone"
}

variable "youtube_api_key" {
  description = "YouTube Data API v3 key for auto-filling video titles (keep out of git; empty falls back to scraping)"
  type        = string
  sensitive   = true
  default     = ""
}
