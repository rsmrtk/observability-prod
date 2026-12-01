variable "name" {
  type = string
}

variable "vpc_id" {
  type = string
}

variable "subnet_id" {
  type = string
}

variable "instance_type" {
  description = "SCP акаунта: лише Free Tier типи"
  type        = string
  default     = "t3.micro"
}
