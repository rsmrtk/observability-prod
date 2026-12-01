# Той самий шар, що pulumi/ml-namespaces, але на Terraform (порівняння: exercises/iac-compare.md).
terraform {
  required_version = ">= 1.10"
  required_providers {
    kubernetes = {
      source  = "hashicorp/kubernetes"
      version = "~> 2.38"
    }
  }
  # Локальний state навмисно: у порівнянні Pulumi теж локальний
}

variable "name" {
  type    = string
  default = "ml-terraform"
}

provider "kubernetes" {
  config_path    = "~/.kube/config"
  config_context = "prod-sim"
}

resource "kubernetes_namespace_v1" "ns" {
  metadata {
    name = var.name
    labels = {
      "pod-security.kubernetes.io/enforce" = "baseline"
      "pod-security.kubernetes.io/warn"    = "restricted"
      "managed-by"                         = "terraform"
    }
  }
}

resource "kubernetes_resource_quota_v1" "quota" {
  metadata {
    name      = "ml-quota"
    namespace = kubernetes_namespace_v1.ns.metadata[0].name
  }
  spec {
    hard = {
      "requests.cpu"    = "4"
      "requests.memory" = "8Gi"
      "pods"            = "30"
    }
  }
}

resource "kubernetes_limit_range_v1" "limits" {
  metadata {
    name      = "ml-defaults"
    namespace = kubernetes_namespace_v1.ns.metadata[0].name
  }
  spec {
    limit {
      type            = "Container"
      default         = { memory = "512Mi" }
      default_request = { cpu = "50m", memory = "128Mi" }
    }
  }
}

resource "kubernetes_network_policy_v1" "deny" {
  metadata {
    name      = "default-deny-ingress"
    namespace = kubernetes_namespace_v1.ns.metadata[0].name
  }
  spec {
    pod_selector {}
    policy_types = ["Ingress"]
  }
}
