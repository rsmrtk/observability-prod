variable "name" {
  type = string
}

variable "repo" {
  description = "owner/repo"
  type        = string
}

variable "ecr_arns" {
  type = list(string)
}

variable "kms_key_arn" {
  type = string
}
