#!/usr/bin/env bash
# Після make down: перевірити, що на проєкті не лишилось нічого, що коштує гроші.
# Шукаємо за тегом Project=prod-sim і за типами ресурсів, які цей тег часто губить.
# Чужі ресурси (інші лаби) не чіпає й не рахує.
set -uo pipefail
NAME="${NAME:-prod-sim}"
R="${AWS_REGION:-eu-north-1}"
FINAL="${1:-}"
bad=0

check() { # опис, команда, що має бути порожнім
  local out
  out="$(eval "$2" 2>/dev/null | tr -s '[:space:]' ' ' | sed 's/^ *//;s/ *$//')"
  if [ -n "$out" ] && [ "$out" != "None" ]; then echo "ЛИШИЛОСЬ  $1: $out"; bad=1; else echo "чисто     $1"; fi
}

TAG="Name=tag:Project,Values=$NAME"
check "EC2 інстанси"      "aws ec2 describe-instances --region $R --filters $TAG Name=instance-state-name,Values=pending,running,stopping,stopped --query 'Reservations[].Instances[].InstanceId' --output text"
check "EBS томи"          "aws ec2 describe-volumes --region $R --filters $TAG --query 'Volumes[].VolumeId' --output text"
check "EBS снапшоти"      "aws ec2 describe-snapshots --region $R --owner-ids self --filters $TAG --query 'Snapshots[].SnapshotId' --output text"
check "NAT gateway"       "aws ec2 describe-nat-gateways --region $R --filter $TAG Name=state,Values=available,pending --query 'NatGateways[].NatGatewayId' --output text"
check "Elastic IP"        "aws ec2 describe-addresses --region $R --filters $TAG --query 'Addresses[].AllocationId' --output text"
check "ENI"               "aws ec2 describe-network-interfaces --region $R --filters $TAG --query 'NetworkInterfaces[].NetworkInterfaceId' --output text"
check "VPC"               "aws ec2 describe-vpcs --region $R --filters $TAG --query 'Vpcs[].VpcId' --output text"
check "VPC endpoints"     "aws ec2 describe-vpc-endpoints --region $R --filters $TAG --query 'VpcEndpoints[].VpcEndpointId' --output text"
check "LB (k8s-* або з тегом)" "aws elbv2 describe-load-balancers --region $R --query \"LoadBalancers[?contains(LoadBalancerName,'k8s-$NAME') || contains(LoadBalancerName,'$NAME')].LoadBalancerName\" --output text"
check "EKS"               "aws eks list-clusters --region $R --query \"clusters[?@=='$NAME']\" --output text"
check "RDS"               "aws rds describe-db-instances --region $R --query \"DBInstances[?DBInstanceIdentifier=='$NAME'].DBInstanceIdentifier\" --output text"
check "RDS снапшоти"      "aws rds describe-db-snapshots --region $R --query \"DBSnapshots[?DBInstanceIdentifier=='$NAME'].DBSnapshotIdentifier\" --output text"
check "ECR"               "aws ecr describe-repositories --region $R --query \"repositories[?starts_with(repositoryName,'$NAME/')].repositoryName\" --output text"
check "CloudWatch логи"   "aws logs describe-log-groups --region $R --query \"logGroups[?contains(logGroupName,'$NAME')].logGroupName\" --output text"
check "S3 (крім state)"   "aws s3api list-buckets --query \"Buckets[?starts_with(Name,'$NAME-') && !contains(Name,'tfstate') && !contains(Name,'pulumi-state')].Name\" --output text"
check "Secrets Manager"   "aws secretsmanager list-secrets --region $R --query \"SecretList[?contains(Name,'$NAME') || contains(Description||'','$NAME')].Name\" --output text"
check "KMS (enabled)"     "for a in \$(aws kms list-aliases --region $R --query \"Aliases[?starts_with(AliasName,'alias/$NAME')].TargetKeyId\" --output text); do aws kms describe-key --region $R --key-id \$a --query \"KeyMetadata[?KeyState=='Enabled'].KeyId\" --output text; done"
check "IAM ролі"          "aws iam list-roles --query \"Roles[?starts_with(RoleName,'$NAME-')].RoleName\" --output text"
check "OIDC GitHub"       "aws iam list-open-id-connect-providers --query \"OpenIDConnectProviderList[?contains(Arn,'token.actions.githubusercontent.com')].Arn\" --output text"

if [ "$FINAL" = "--final" ]; then
  check "State-бакет" "aws s3api list-buckets --query \"Buckets[?(starts_with(Name,'$NAME-tfstate') || starts_with(Name,'$NAME-pulumi-state'))].Name\" --output text"
  check "SNS топік"   "aws sns list-topics --region $R --query \"Topics[?contains(TopicArn,'$NAME-budget')].TopicArn\" --output text"
  check "Budget"      "aws budgets describe-budgets --account-id \$(aws sts get-caller-identity --query Account --output text) --query \"Budgets[?BudgetName=='$NAME-daily'].BudgetName\" --output text"
fi

exit $bad
