variable "region" {
  type    = string
  default = "eu-north-1"
}

variable "name" {
  type    = string
  default = "prod-sim"
}

variable "github_repo" {
  description = "owner/repo, якому дозволено OIDC-роль"
  type        = string
  default     = "rsmrtk/observability-prod"
}

variable "db_instance_class" {
  type    = string
  default = "db.t4g.micro"
}

variable "db_multi_az" {
  description = "Вимкнено: дорого. Вмикається на час вправи failover"
  type        = bool
  default     = false
}

variable "db_deletion_protection" {
  description = "У проді true. На стенді false, щоб make down працював"
  type        = bool
  default     = false
}

variable "force_destroy_buckets" {
  type    = bool
  default = true
}
