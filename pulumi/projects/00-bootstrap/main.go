package main

import (
	"fmt"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/budgets"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/kms"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/s3"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/sns"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"prodsim/pkg/config"
)

type bootstrapConfig struct {
	DailyBudgetUSD int    `json:"dailyBudgetUsd"`
	BudgetEmail    string `json:"budgetEmail"`
}

func (c bootstrapConfig) Validate() error {
	if c.DailyBudgetUSD <= 0 {
		return fmt.Errorf("dailyBudgetUsd має бути > 0")
	}
	return nil
}

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		base, err := config.LoadBase(ctx)
		if err != nil {
			return err
		}
		bc, err := config.Load(ctx, "bootstrap", bootstrapConfig{DailyBudgetUSD: 6})
		if err != nil {
			return err
		}
		prov, err := aws.NewProvider(ctx, "aws", &aws.ProviderArgs{
			Region: pulumi.String(base.Region), DefaultTags: &aws.ProviderDefaultTagsArgs{Tags: pulumi.ToStringMap(base.Tags("bootstrap"))},
		})
		if err != nil {
			return err
		}
		p := pulumi.Provider(prov)
		// Критичні ресурси: Protect не дає `pulumi destroy` зачепити стан і ключ секретів
		prot := pulumi.Protect(true)
		acct, err := aws.GetCallerIdentity(ctx, nil, p)
		if err != nil {
			return err
		}

		// KMS-ключ для secrets provider Pulumi (awskms://alias/...) і для стану
		key, err := kms.NewKey(ctx, "pulumi", &kms.KeyArgs{Description: pulumi.String(base.Name + " pulumi secrets and state"), EnableKeyRotation: pulumi.Bool(true), DeletionWindowInDays: pulumi.Int(7)}, p, prot)
		if err != nil {
			return err
		}
		if _, err = kms.NewAlias(ctx, "pulumi", &kms.AliasArgs{Name: pulumi.Sprintf("alias/%s-pulumi", base.Name), TargetKeyId: key.KeyId}, p); err != nil {
			return err
		}

		bucket, err := s3.NewBucketV2(ctx, "state", &s3.BucketV2Args{Bucket: pulumi.Sprintf("%s-pulumi-state-%s", base.Name, acct.AccountId), ForceDestroy: pulumi.Bool(true)}, p, prot)
		if err != nil {
			return err
		}
		if _, err = s3.NewBucketVersioning(ctx, "state", &s3.BucketVersioningArgs{Bucket: bucket.ID(), VersioningConfiguration: &s3.BucketVersioningVersioningConfigurationArgs{Status: pulumi.String("Enabled")}}, p); err != nil {
			return err
		}
		if _, err = s3.NewBucketServerSideEncryptionConfiguration(ctx, "state", &s3.BucketServerSideEncryptionConfigurationArgs{
			Bucket: bucket.ID(),
			Rules: s3.BucketServerSideEncryptionConfigurationRuleArray{&s3.BucketServerSideEncryptionConfigurationRuleArgs{
				ApplyServerSideEncryptionByDefault: &s3.BucketServerSideEncryptionConfigurationRuleApplyServerSideEncryptionByDefaultArgs{SseAlgorithm: pulumi.String("aws:kms"), KmsMasterKeyId: key.Arn},
				BucketKeyEnabled:                   pulumi.Bool(true),
			}},
		}, p); err != nil {
			return err
		}
		if _, err = s3.NewBucketPublicAccessBlock(ctx, "state", &s3.BucketPublicAccessBlockArgs{
			Bucket: bucket.ID(), BlockPublicAcls: pulumi.Bool(true), BlockPublicPolicy: pulumi.Bool(true), IgnorePublicAcls: pulumi.Bool(true), RestrictPublicBuckets: pulumi.Bool(true),
		}, p); err != nil {
			return err
		}

		// Бюджет з SNS
		topic, err := sns.NewTopic(ctx, "budget", &sns.TopicArgs{}, p)
		if err != nil {
			return err
		}
		doc := iam.GetPolicyDocumentOutput(ctx, iam.GetPolicyDocumentOutputArgs{Statements: iam.GetPolicyDocumentStatementArray{iam.GetPolicyDocumentStatementArgs{
			Actions: pulumi.StringArray{pulumi.String("sns:Publish")}, Resources: pulumi.StringArray{topic.Arn},
			Principals: iam.GetPolicyDocumentStatementPrincipalArray{iam.GetPolicyDocumentStatementPrincipalArgs{Type: pulumi.String("Service"), Identifiers: pulumi.StringArray{pulumi.String("budgets.amazonaws.com")}}},
		}}}, p)
		tp, err := sns.NewTopicPolicy(ctx, "budget", &sns.TopicPolicyArgs{Arn: topic.Arn, Policy: doc.Json()}, p)
		if err != nil {
			return err
		}
		if bc.BudgetEmail != "" {
			if _, err = sns.NewTopicSubscription(ctx, "budget-email", &sns.TopicSubscriptionArgs{Topic: topic.Arn, Protocol: pulumi.String("email"), Endpoint: pulumi.String(bc.BudgetEmail)}, p); err != nil {
				return err
			}
		}
		if _, err = budgets.NewBudget(ctx, "daily", &budgets.BudgetArgs{
			BudgetType: pulumi.String("COST"), LimitAmount: pulumi.Sprintf("%d", bc.DailyBudgetUSD), LimitUnit: pulumi.String("USD"), TimeUnit: pulumi.String("DAILY"),
			Notifications: budgets.BudgetNotificationArray{&budgets.BudgetNotificationArgs{
				ComparisonOperator: pulumi.String("GREATER_THAN"), Threshold: pulumi.Float64(80), ThresholdType: pulumi.String("PERCENTAGE"),
				NotificationType: pulumi.String("ACTUAL"), SubscriberSnsTopicArns: pulumi.StringArray{topic.Arn},
			}},
		}, p, pulumi.DependsOn([]pulumi.Resource{tp})); err != nil {
			return err
		}

		ctx.Export("stateBucket", bucket.Bucket)
		ctx.Export("secretsProvider", pulumi.Sprintf("awskms://alias/%s-pulumi?region=%s", base.Name, base.Region))
		return nil
	})
}
