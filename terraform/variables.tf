variable "project_id" {
  description = "GCP Project ID"
  type        = string
}

variable "region" {
  description = "Primary GCP region (locked to US Always Free single-region locations)"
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
  description = "Optional User-Agent substring pinned by deviceLock middleware (e.g. iPhone)"
  type        = string
  default     = ""
}

variable "youtube_api_key" {
  description = "Optional YouTube Data API v3 key for auto-filling video titles (keep out of git; empty falls back to official YouTube oEmbed)"
  type        = string
  sensitive   = true
  default     = ""
}
