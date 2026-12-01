variable "name" {
  type = string
}

variable "policy_json" {
  type = string
}

variable "cluster_name" {
  description = "Порожньо = лише роль, без асоціації (її створює addon)"
  type        = string
  default     = ""
}

variable "namespace" {
  type    = string
  default = ""
}

variable "service_account" {
  type    = string
  default = ""
}
