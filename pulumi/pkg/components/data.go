package components

import (
	"fmt"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ec2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ecr"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/rds"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/s3"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/vpc"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// ---- EncryptedBucket: SSE-KMS, public access block, опційний lifecycle ----

type EncryptedBucketArgs struct {
	KmsKeyArn  pulumi.StringInput
	ExpireDays int // 0 = без lifecycle
}

type EncryptedBucket struct {
	pulumi.ResourceState
	Name pulumi.StringOutput
	Arn  pulumi.StringOutput
}

func NewEncryptedBucket(ctx *pulumi.Context, name string, args *EncryptedBucketArgs, opts ...pulumi.ResourceOption) (*EncryptedBucket, error) {
	c := &EncryptedBucket{}
	if err := ctx.RegisterComponentResource("prodsim:data:EncryptedBucket", name, c, opts...); err != nil {
		return nil, err
	}
	parent := pulumi.Parent(c)
	b, err := s3.NewBucketV2(ctx, name, &s3.BucketV2Args{ForceDestroy: pulumi.Bool(true)}, parent)
	if err != nil {
		return nil, err
	}
	if _, err = s3.NewBucketServerSideEncryptionConfiguration(ctx, name, &s3.BucketServerSideEncryptionConfigurationArgs{
		Bucket: b.ID(),
		Rules: s3.BucketServerSideEncryptionConfigurationRuleArray{&s3.BucketServerSideEncryptionConfigurationRuleArgs{
			ApplyServerSideEncryptionByDefault: &s3.BucketServerSideEncryptionConfigurationRuleApplyServerSideEncryptionByDefaultArgs{SseAlgorithm: pulumi.String("aws:kms"), KmsMasterKeyId: args.KmsKeyArn},
			BucketKeyEnabled:                   pulumi.Bool(true),
		}},
	}, parent); err != nil {
		return nil, err
	}
	if _, err = s3.NewBucketPublicAccessBlock(ctx, name, &s3.BucketPublicAccessBlockArgs{
		Bucket: b.ID(), BlockPublicAcls: pulumi.Bool(true), BlockPublicPolicy: pulumi.Bool(true), IgnorePublicAcls: pulumi.Bool(true), RestrictPublicBuckets: pulumi.Bool(true),
	}, parent); err != nil {
		return nil, err
	}
	if args.ExpireDays > 0 {
		if _, err = s3.NewBucketLifecycleConfiguration(ctx, name, &s3.BucketLifecycleConfigurationArgs{
			Bucket: b.ID(),
			Rules: s3.BucketLifecycleConfigurationRuleArray{&s3.BucketLifecycleConfigurationRuleArgs{
				Id: pulumi.String("expire"), Status: pulumi.String("Enabled"),
				Filter:     &s3.BucketLifecycleConfigurationRuleFilterArgs{},
				Expiration: &s3.BucketLifecycleConfigurationRuleExpirationArgs{Days: pulumi.Int(args.ExpireDays)},
			}},
		}, parent); err != nil {
			return nil, err
		}
	}
	c.Name, c.Arn = b.Bucket, b.Arn
	return c, ctx.RegisterResourceOutputs(c, pulumi.Map{"name": c.Name, "arn": c.Arn})
}

// ---- PostgresInstance: RDS з паролем у Secrets Manager під нашим CMK ----

type PostgresArgs struct {
	VpcID, KmsKeyArn pulumi.StringInput
	SubnetIDs        pulumi.StringArrayInput
	AllowFromSgIDs   []pulumi.StringInput
	InstanceClass    string
	MultiAZ          bool
	DeletionProtect  bool
}

type PostgresInstance struct {
	pulumi.ResourceState
	Endpoint  pulumi.StringOutput
	SecretArn pulumi.StringOutput
	SgID      pulumi.StringOutput
}

func NewPostgresInstance(ctx *pulumi.Context, name string, args *PostgresArgs, opts ...pulumi.ResourceOption) (*PostgresInstance, error) {
	c := &PostgresInstance{}
	if err := ctx.RegisterComponentResource("prodsim:data:PostgresInstance", name, c, opts...); err != nil {
		return nil, err
	}
	parent := pulumi.Parent(c)
	sub, err := rds.NewSubnetGroup(ctx, name, &rds.SubnetGroupArgs{SubnetIds: args.SubnetIDs}, parent)
	if err != nil {
		return nil, err
	}
	sg, err := ec2.NewSecurityGroup(ctx, name, &ec2.SecurityGroupArgs{VpcId: args.VpcID, Description: pulumi.String("Postgres from allowed security groups")}, parent)
	if err != nil {
		return nil, err
	}
	for i, from := range args.AllowFromSgIDs {
		if _, err = vpc.NewSecurityGroupIngressRule(ctx, name+"-"+itoa(i), &vpc.SecurityGroupIngressRuleArgs{
			SecurityGroupId: sg.ID(), ReferencedSecurityGroupId: from, IpProtocol: pulumi.String("tcp"), FromPort: pulumi.Int(5432), ToPort: pulumi.Int(5432),
		}, parent); err != nil {
			return nil, err
		}
	}
	db, err := rds.NewInstance(ctx, name, &rds.InstanceArgs{
		Identifier: pulumi.String(name), Engine: pulumi.String("postgres"), EngineVersion: pulumi.String("17"), InstanceClass: pulumi.String(args.InstanceClass),
		AllocatedStorage: pulumi.Int(20), StorageType: pulumi.String("gp3"), StorageEncrypted: pulumi.Bool(true), KmsKeyId: args.KmsKeyArn,
		DbName: pulumi.String("postgres"), Username: pulumi.String("pgadmin"),
		ManageMasterUserPassword: pulumi.Bool(true), MasterUserSecretKmsKeyId: args.KmsKeyArn,
		MultiAz: pulumi.Bool(args.MultiAZ), DbSubnetGroupName: sub.Name, VpcSecurityGroupIds: pulumi.StringArray{sg.ID()}, PubliclyAccessible: pulumi.Bool(false),
		BackupRetentionPeriod: pulumi.Int(1), DeletionProtection: pulumi.Bool(args.DeletionProtect), SkipFinalSnapshot: pulumi.Bool(true), ApplyImmediately: pulumi.Bool(true),
	}, parent, pulumi.Protect(args.DeletionProtect))
	if err != nil {
		return nil, err
	}
	c.Endpoint = db.Address
	c.SecretArn = db.MasterUserSecrets.Index(pulumi.Int(0)).SecretArn().Elem()
	c.SgID = sg.ID().ToStringOutput()
	return c, ctx.RegisterResourceOutputs(c, pulumi.Map{"endpoint": c.Endpoint, "secretArn": c.SecretArn})
}

// ---- GithubOIDCRole: CI без статичних ключів, пуш в ECR лише з main ----

type GithubOIDCArgs struct {
	Repo      string // owner/repo
	EcrArns   []pulumi.StringInput
	KmsKeyArn pulumi.StringInput
}

type GithubOIDCRole struct {
	pulumi.ResourceState
	RoleArn pulumi.StringOutput
}

func NewGithubOIDCRole(ctx *pulumi.Context, name string, args *GithubOIDCArgs, opts ...pulumi.ResourceOption) (*GithubOIDCRole, error) {
	c := &GithubOIDCRole{}
	if err := ctx.RegisterComponentResource("prodsim:data:GithubOIDCRole", name, c, opts...); err != nil {
		return nil, err
	}
	parent := pulumi.Parent(c)
	prov, err := iam.NewOpenIdConnectProvider(ctx, name, &iam.OpenIdConnectProviderArgs{
		Url: pulumi.String("https://token.actions.githubusercontent.com"), ClientIdLists: pulumi.StringArray{pulumi.String("sts.amazonaws.com")},
	}, parent)
	if err != nil {
		return nil, err
	}
	trust := prov.Arn.ApplyT(func(arn string) string {
		return `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Federated":"` + arn + `"},"Action":"sts:AssumeRoleWithWebIdentity",` +
			`"Condition":{"StringEquals":{"token.actions.githubusercontent.com:aud":"sts.amazonaws.com"},` +
			`"StringLike":{"token.actions.githubusercontent.com:sub":"repo:` + args.Repo + `:ref:refs/heads/main"}}}]}`
	}).(pulumi.StringOutput)
	role, err := iam.NewRole(ctx, name, &iam.RoleArgs{AssumeRolePolicy: trust}, parent)
	if err != nil {
		return nil, err
	}
	var arns []interface{}
	for _, a := range args.EcrArns {
		arns = append(arns, a)
	}
	arns = append(arns, args.KmsKeyArn)
	pol := pulumi.All(arns...).ApplyT(func(v []interface{}) string {
		var repos string
		for i := 0; i < len(v)-1; i++ {
			if i > 0 {
				repos += ","
			}
			repos += `"` + v[i].(string) + `"`
		}
		kms := v[len(v)-1].(string)
		return `{"Version":"2012-10-17","Statement":[` +
			`{"Effect":"Allow","Action":"ecr:GetAuthorizationToken","Resource":"*"},` +
			`{"Effect":"Allow","Action":["ecr:BatchCheckLayerAvailability","ecr:CompleteLayerUpload","ecr:InitiateLayerUpload","ecr:PutImage","ecr:UploadLayerPart","ecr:BatchGetImage","ecr:GetDownloadUrlForLayer"],"Resource":[` + repos + `]},` +
			`{"Effect":"Allow","Action":["kms:GenerateDataKey","kms:Decrypt"],"Resource":"` + kms + `"}]}`
	}).(pulumi.StringOutput)
	if _, err = iam.NewRolePolicy(ctx, name, &iam.RolePolicyArgs{Role: role.ID(), Policy: pol}, parent); err != nil {
		return nil, err
	}
	c.RoleArn = role.Arn
	return c, ctx.RegisterResourceOutputs(c, pulumi.Map{"roleArn": c.RoleArn})
}

// ---- Registry: ECR з KMS, сканом і lifecycle ----

func NewRegistry(ctx *pulumi.Context, name, repo string, immutable bool, kmsArn pulumi.StringInput, opts ...pulumi.ResourceOption) (*ecr.Repository, error) {
	mut := "MUTABLE"
	if immutable {
		mut = "IMMUTABLE"
	}
	r, err := ecr.NewRepository(ctx, name, &ecr.RepositoryArgs{
		Name: pulumi.String(repo), ImageTagMutability: pulumi.String(mut), ForceDelete: pulumi.Bool(true),
		EncryptionConfigurations:   ecr.RepositoryEncryptionConfigurationArray{&ecr.RepositoryEncryptionConfigurationArgs{EncryptionType: pulumi.String("KMS"), KmsKey: kmsArn}},
		ImageScanningConfiguration: &ecr.RepositoryImageScanningConfigurationArgs{ScanOnPush: pulumi.Bool(true)},
	}, opts...)
	if err != nil {
		return nil, err
	}
	_, err = ecr.NewLifecyclePolicy(ctx, name, &ecr.LifecyclePolicyArgs{
		Repository: r.Name,
		Policy:     pulumi.String(`{"rules":[{"rulePriority":1,"description":"keep last 15","selection":{"tagStatus":"any","countType":"imageCountMoreThan","countNumber":15},"action":{"type":"expire"}}]}`),
	}, opts...)
	return r, err
}

func itoa(i int) string { return fmt.Sprintf("%d", i) }
