variable "bucket" {
  description = "Глобально унікальне ім'я бакета"
  type        = string
}

variable "kms_key_arn" {
  type = string
}

variable "expire_days" {
  description = "0 = без lifecycle"
  type        = number
  default     = 0
}

variable "force_destroy" {
  description = "true лише на стенді; у проді false"
  type        = bool
  default     = false
}
