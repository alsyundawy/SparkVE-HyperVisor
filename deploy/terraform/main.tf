# SparkVE-HyperVisor Terraform Module (ECO-02 Starter)
# Uses standard HTTP/TLS control-plane API calls (zero proprietary providers).
terraform {
  required_version = ">= 1.10"
  required_providers {
    http = {
      source  = "hashicorp/http"
      version = "~> 3.5"
    }
  }
}

variable "endpoint" {
  description = "Base HTTPS URL of the SparkVE control plane (e.g. https://sparkve.example.com)"
  type        = string
}

variable "bearer_token" {
  description = "Scoped SparkVE API Bearer token (supply via TF_VAR_bearer_token; never commit)"
  type        = string
  sensitive   = true
}

data "http" "sparkve_health" {
  url = "${trimright(var.endpoint, "/")}/api/health"
  request_headers = {
    Accept = "application/json"
  }
}

data "http" "sparkve_overview" {
  url = "${trimright(var.endpoint, "/")}/api/cluster/overview"
  request_headers = {
    Accept        = "application/json"
    Authorization = "Bearer ${var.bearer_token}"
  }
}

output "health" {
  description = "Live SparkVE control-plane health response"
  value       = jsondecode(data.http.sparkve_health.response_body)
}

output "node_count" {
  description = "Number of observed cluster nodes"
  value       = length(jsondecode(data.http.sparkve_overview.response_body).nodes)
}
