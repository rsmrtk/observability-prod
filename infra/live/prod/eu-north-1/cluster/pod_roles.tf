# Політики найменших прав; одна роль на одного споживача (namespace/serviceaccount)
locals {
  kms_arn = local.in["data/kms_key_arn"]

  bucket_policy = { for b in ["mlflow", "telemetry", "airflow"] : b => jsonencode({
    Version = "2012-10-17"
    Statement = [
      { Effect = "Allow", Action = ["s3:ListBucket", "s3:GetBucketLocation"], Resource = local.in["data/bucket_arn_${b}"] },
      { Effect = "Allow", Action = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload"], Resource = "${local.in["data/bucket_arn_${b}"]}/*" },
      { Effect = "Allow", Action = ["kms:Decrypt", "kms:GenerateDataKey", "kms:DescribeKey"], Resource = local.kms_arn },
    ]
  }) }

  pod_roles = {
    lbc = {
      namespace = "kube-system", sa = "aws-load-balancer-controller", association = true
      policy    = file("${path.module}/lbc-policy.json")
    }
    ebs-csi = {
      namespace = "kube-system", sa = "ebs-csi-controller-sa", association = false # створює addon
      policy = jsonencode({
        Version = "2012-10-17"
        Statement = [
          { Effect = "Allow", Resource = "*", Action = ["ec2:CreateSnapshot", "ec2:AttachVolume", "ec2:DetachVolume", "ec2:ModifyVolume", "ec2:DescribeAvailabilityZones", "ec2:DescribeInstances", "ec2:DescribeSnapshots", "ec2:DescribeTags", "ec2:DescribeVolumes", "ec2:DescribeVolumesModifications", "ec2:CreateVolume", "ec2:DeleteVolume", "ec2:DeleteSnapshot", "ec2:CreateTags"] },
          { Effect = "Allow", Resource = "*", Action = ["kms:CreateGrant", "kms:Decrypt", "kms:DescribeKey", "kms:GenerateDataKeyWithoutPlaintext", "kms:ReEncrypt*"] },
        ]
      })
    }
    cluster-autoscaler = {
      namespace = "kube-system", sa = "cluster-autoscaler", association = true
      policy = jsonencode({
        Version = "2012-10-17"
        Statement = [
          { Effect = "Allow", Resource = "*", Action = ["autoscaling:DescribeAutoScalingGroups", "autoscaling:DescribeAutoScalingInstances", "autoscaling:DescribeLaunchConfigurations", "autoscaling:DescribeScalingActivities", "autoscaling:DescribeTags", "ec2:DescribeImages", "ec2:DescribeInstanceTypes", "ec2:DescribeLaunchTemplateVersions", "ec2:GetInstanceTypesFromInstanceRequirements", "eks:DescribeNodegroup"] },
          { Effect = "Allow", Resource = "*", Action = ["autoscaling:SetDesiredCapacity", "autoscaling:TerminateInstanceInAutoScalingGroup"], Condition = { StringEquals = { "aws:ResourceTag/k8s.io/cluster-autoscaler/enabled" = "true" } } },
        ]
      })
    }
    external-secrets = {
      namespace = "external-secrets", sa = "external-secrets", association = true
      policy = jsonencode({
        Version = "2012-10-17"
        Statement = [
          { Effect = "Allow", Action = ["secretsmanager:GetSecretValue", "secretsmanager:DescribeSecret"], Resource = local.in["data/rds_secret_arn"] },
          { Effect = "Allow", Action = ["kms:Decrypt", "kms:DescribeKey"], Resource = local.kms_arn },
        ]
      })
    }
    mlflow  = { namespace = "mlflow", sa = "mlflow", association = true, policy = local.bucket_policy["mlflow"] }
    tempo   = { namespace = "observability", sa = "tempo", association = true, policy = local.bucket_policy["telemetry"] }
    loki    = { namespace = "observability", sa = "loki", association = true, policy = local.bucket_policy["telemetry"] }
    airflow = { namespace = "airflow", sa = "airflow", association = true, policy = local.bucket_policy["airflow"] }
  }
}

module "pod_role" {
  source   = "../../../../modules/pod-identity-role"
  for_each = local.pod_roles

  name            = "${var.name}-pod-${each.key}"
  policy_json     = each.value.policy
  cluster_name    = each.value.association ? module.eks.cluster_name : ""
  namespace       = each.value.namespace
  service_account = each.value.sa
}
