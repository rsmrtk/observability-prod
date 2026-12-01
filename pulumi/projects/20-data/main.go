package main

import (
	"fmt"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/kms"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"prodsim/pkg/components"
	"prodsim/pkg/config"
	"prodsim/pkg/refs"
)

type dataConfig struct {
	GithubRepo   string `json:"githubRepo"`
	DbClass      string `json:"dbClass"`
	DbMultiAZ    bool   `json:"dbMultiAz"`
	DbProtect    bool   `json:"dbProtect"`
	TelemetryTTL int    `json:"telemetryTtlDays"`
}

func (c dataConfig) Validate() error {
	if c.GithubRepo == "" || c.DbClass == "" {
		return fmt.Errorf("githubRepo і dbClass обов'язкові")
	}
	return nil
}

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		base, err := config.LoadBase(ctx)
		if err != nil {
			return err
		}
		dc, err := config.Load(ctx, "data", dataConfig{GithubRepo: "rsmrtk/observability-prod", DbClass: "db.t4g.micro", TelemetryTTL: 3})
		if err != nil {
			return err
		}
		net, err := refs.NewNetwork(ctx, base.Org, ctx.Stack())
		if err != nil {
			return err
		}
		prov, err := aws.NewProvider(ctx, "aws", &aws.ProviderArgs{
			Region: pulumi.String(base.Region), DefaultTags: &aws.ProviderDefaultTagsArgs{Tags: pulumi.ToStringMap(base.Tags("data"))},
		})
		if err != nil {
			return err
		}
		p, ps := pulumi.Provider(prov), pulumi.Providers(prov)

		// Один CMK платформи (CMEK-підхід): S3, RDS, секрети, ECR. Захищений від випадкового видалення
		key, err := kms.NewKey(ctx, "data", &kms.KeyArgs{Description: pulumi.String(base.Name + " data encryption"), EnableKeyRotation: pulumi.Bool(true), DeletionWindowInDays: pulumi.Int(7)}, p, pulumi.Protect(base.Env == "prod" && dc.DbProtect))
		if err != nil {
			return err
		}

		buckets := map[string]*components.EncryptedBucket{}
		for _, n := range []string{"mlflow", "telemetry", "airflow"} {
			ttl := 0
			if n == "telemetry" {
				ttl = dc.TelemetryTTL
			}
			b, err := components.NewEncryptedBucket(ctx, n, &components.EncryptedBucketArgs{KmsKeyArn: key.Arn, ExpireDays: ttl}, ps)
			if err != nil {
				return err
			}
			buckets[n] = b
			ctx.Export("bucketName-"+n, b.Name)
			ctx.Export("bucketArn-"+n, b.Arn)
		}

		demo, err := components.NewRegistry(ctx, "demo-api", base.Name+"/demo-api", true, key.Arn, p)
		if err != nil {
			return err
		}
		mlflow, err := components.NewRegistry(ctx, "mlflow", base.Name+"/mlflow", false, key.Arn, p)
		if err != nil {
			return err
		}

		db, err := components.NewPostgresInstance(ctx, base.Name, &components.PostgresArgs{
			VpcID: net.VpcID, KmsKeyArn: key.Arn, SubnetIDs: net.PrivateSubnets, AllowFromSgIDs: []pulumi.StringInput{net.BastionSgID},
			InstanceClass: dc.DbClass, MultiAZ: dc.DbMultiAZ, DeletionProtect: dc.DbProtect,
		}, ps)
		if err != nil {
			return err
		}
		gh, err := components.NewGithubOIDCRole(ctx, "github", &components.GithubOIDCArgs{Repo: dc.GithubRepo, EcrArns: []pulumi.StringInput{demo.Arn}, KmsKeyArn: key.Arn}, ps)
		if err != nil {
			return err
		}

		ctx.Export("kmsKeyArn", key.Arn)
		ctx.Export("ecrDemoUrl", demo.RepositoryUrl)
		ctx.Export("ecrMlflowUrl", mlflow.RepositoryUrl)
		ctx.Export("rdsEndpoint", db.Endpoint)
		ctx.Export("rdsSecretArn", db.SecretArn)
		ctx.Export("rdsSgId", db.SgID)
		ctx.Export("githubRoleArn", gh.RoleArn)
		return nil
	})
}
