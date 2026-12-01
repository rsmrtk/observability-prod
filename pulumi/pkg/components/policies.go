package components

import (
	"fmt"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// Політики найменших прав для Pod Identity ролей. Пишуться як JSON-шаблони над Output-ами,
// без створення ресурсів всередині Apply.

func BucketRW(bucketArn, kmsArn pulumi.StringInput) pulumi.StringOutput {
	return pulumi.All(bucketArn, kmsArn).ApplyT(func(v []interface{}) string {
		b, k := v[0].(string), v[1].(string)
		return fmt.Sprintf(`{"Version":"2012-10-17","Statement":[
{"Effect":"Allow","Action":["s3:ListBucket","s3:GetBucketLocation"],"Resource":"%s"},
{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject","s3:DeleteObject","s3:AbortMultipartUpload"],"Resource":"%s/*"},
{"Effect":"Allow","Action":["kms:Decrypt","kms:GenerateDataKey","kms:DescribeKey"],"Resource":"%s"}]}`, b, b, k)
	}).(pulumi.StringOutput)
}

func SecretRead(secretArn, kmsArn pulumi.StringInput) pulumi.StringOutput {
	return pulumi.All(secretArn, kmsArn).ApplyT(func(v []interface{}) string {
		return fmt.Sprintf(`{"Version":"2012-10-17","Statement":[
{"Effect":"Allow","Action":["secretsmanager:GetSecretValue","secretsmanager:DescribeSecret"],"Resource":"%s"},
{"Effect":"Allow","Action":["kms:Decrypt","kms:DescribeKey"],"Resource":"%s"}]}`, v[0], v[1])
	}).(pulumi.StringOutput)
}

func Static(doc string) pulumi.StringInput { return pulumi.String(doc) }

const AutoscalerPolicy = `{"Version":"2012-10-17","Statement":[
{"Effect":"Allow","Action":["autoscaling:DescribeAutoScalingGroups","autoscaling:DescribeAutoScalingInstances","autoscaling:DescribeLaunchConfigurations","autoscaling:DescribeScalingActivities","autoscaling:DescribeTags","ec2:DescribeImages","ec2:DescribeInstanceTypes","ec2:DescribeLaunchTemplateVersions","ec2:GetInstanceTypesFromInstanceRequirements","eks:DescribeNodegroup"],"Resource":"*"},
{"Effect":"Allow","Action":["autoscaling:SetDesiredCapacity","autoscaling:TerminateInstanceInAutoScalingGroup"],"Resource":"*","Condition":{"StringEquals":{"aws:ResourceTag/k8s.io/cluster-autoscaler/enabled":"true"}}}]}`

const EbsCSIPolicy = `{"Version":"2012-10-17","Statement":[
{"Effect":"Allow","Action":["ec2:CreateSnapshot","ec2:AttachVolume","ec2:DetachVolume","ec2:ModifyVolume","ec2:DescribeAvailabilityZones","ec2:DescribeInstances","ec2:DescribeSnapshots","ec2:DescribeTags","ec2:DescribeVolumes","ec2:DescribeVolumesModifications","ec2:CreateVolume","ec2:DeleteVolume","ec2:DeleteSnapshot","ec2:CreateTags"],"Resource":"*"},
{"Effect":"Allow","Action":["kms:CreateGrant","kms:Decrypt","kms:DescribeKey","kms:GenerateDataKeyWithoutPlaintext","kms:ReEncrypt*"],"Resource":"*"}]}`
