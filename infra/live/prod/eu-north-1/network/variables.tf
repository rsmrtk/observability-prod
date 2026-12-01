variable "region" {
  type    = string
  default = "eu-north-1"

  validation {
    condition     = var.region == "eu-north-1"
    error_message = "SCP акаунта дозволяє лише eu-north-1."
  }
}

variable "name" {
  type    = string
  default = "prod-sim"
}

variable "vpc_cidr" {
  type    = string
  default = "10.40.0.0/16"
}

variable "enable_ecr_endpoints" {
  description = "Interface endpoints для ECR коштують ~$0.04/год на AZ; вмикається у вправі NAT vs endpoint"
  type        = bool
  default     = false
}

variable "bastion_instance_type" {
  type    = string
  default = "t3.micro"
}
