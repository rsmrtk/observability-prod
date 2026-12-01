// Двійник Terraform-стеків 10-network (VPC, NAT, S3 endpoint, bastion) та частини 20-data
// (KMS, S3, ECR). Лише для порівняння: `pulumi preview`. Застосовувати поверх Terraform не можна:
// ресурси мають ті самі імена й тег Project=prod-sim.
package main

import (
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ec2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ecr"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/kms"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/s3"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ssm"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

const (
	name = "prod-sim"
	cidr = "10.40.0.0/16"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		tags := pulumi.StringMap{"Project": pulumi.String(name), "Owner": pulumi.String("me"), "TTL": pulumi.String("ephemeral"), "ManagedBy": pulumi.String("pulumi")}
		named := func(n string) pulumi.StringMap {
			m := pulumi.StringMap{"Name": pulumi.String(n)}
			for k, v := range tags {
				m[k] = v
			}
			return m
		}

		azs, err := aws.GetAvailabilityZones(ctx, &aws.GetAvailabilityZonesArgs{State: strPtr("available")})
		if err != nil {
			return err
		}

		vpc, err := ec2.NewVpc(ctx, "vpc", &ec2.VpcArgs{
			CidrBlock: pulumi.String(cidr), EnableDnsSupport: pulumi.Bool(true), EnableDnsHostnames: pulumi.Bool(true), Tags: named(name),
		})
		if err != nil {
			return err
		}
		igw, err := ec2.NewInternetGateway(ctx, "igw", &ec2.InternetGatewayArgs{VpcId: vpc.ID(), Tags: named(name)})
		if err != nil {
			return err
		}

		var pub, priv []*ec2.Subnet
		for i := 0; i < 2; i++ {
			az := pulumi.String(azs.Names[i])
			p, err := ec2.NewSubnet(ctx, "public-"+itoa(i), &ec2.SubnetArgs{
				VpcId: vpc.ID(), AvailabilityZone: az, CidrBlock: pulumi.String("10.40." + itoa(101+i) + ".0/24"), MapPublicIpOnLaunch: pulumi.Bool(false),
				Tags: withTag(named(name+"-public-"+itoa(i)), "kubernetes.io/role/elb", "1"),
			})
			if err != nil {
				return err
			}
			q, err := ec2.NewSubnet(ctx, "private-"+itoa(i), &ec2.SubnetArgs{
				VpcId: vpc.ID(), AvailabilityZone: az, CidrBlock: pulumi.String("10.40." + itoa(1+i) + ".0/24"),
				Tags: withTag(named(name+"-private-"+itoa(i)), "kubernetes.io/role/internal-elb", "1"),
			})
			if err != nil {
				return err
			}
			pub, priv = append(pub, p), append(priv, q)
		}

		// Один NAT на обидві AZ (дешево; ціна: залежність від однієї AZ)
		eip, err := ec2.NewEip(ctx, "nat-eip", &ec2.EipArgs{Domain: pulumi.String("vpc"), Tags: named(name + "-nat")})
		if err != nil {
			return err
		}
		nat, err := ec2.NewNatGateway(ctx, "nat", &ec2.NatGatewayArgs{AllocationId: eip.ID(), SubnetId: pub[0].ID(), Tags: named(name)}, pulumi.DependsOn([]pulumi.Resource{igw}))
		if err != nil {
			return err
		}

		pubRT, err := ec2.NewRouteTable(ctx, "public-rt", &ec2.RouteTableArgs{
			VpcId: vpc.ID(), Routes: ec2.RouteTableRouteArray{&ec2.RouteTableRouteArgs{CidrBlock: pulumi.String("0.0.0.0/0"), GatewayId: igw.ID()}}, Tags: named(name + "-public"),
		})
		if err != nil {
			return err
		}
		privRT, err := ec2.NewRouteTable(ctx, "private-rt", &ec2.RouteTableArgs{
			VpcId: vpc.ID(), Routes: ec2.RouteTableRouteArray{&ec2.RouteTableRouteArgs{CidrBlock: pulumi.String("0.0.0.0/0"), NatGatewayId: nat.ID()}}, Tags: named(name + "-private"),
		})
		if err != nil {
			return err
		}
		for i := 0; i < 2; i++ {
			if _, err = ec2.NewRouteTableAssociation(ctx, "pub-assoc-"+itoa(i), &ec2.RouteTableAssociationArgs{SubnetId: pub[i].ID(), RouteTableId: pubRT.ID()}); err != nil {
				return err
			}
			if _, err = ec2.NewRouteTableAssociation(ctx, "priv-assoc-"+itoa(i), &ec2.RouteTableAssociationArgs{SubnetId: priv[i].ID(), RouteTableId: privRT.ID()}); err != nil {
				return err
			}
		}

		// Безкоштовний S3 gateway endpoint: трафік до S3 не йде через NAT
		if _, err = ec2.NewVpcEndpoint(ctx, "s3", &ec2.VpcEndpointArgs{
			VpcId: vpc.ID(), ServiceName: pulumi.String("com.amazonaws.eu-north-1.s3"), VpcEndpointType: pulumi.String("Gateway"),
			RouteTableIds: pulumi.StringArray{privRT.ID()}, Tags: named(name + "-s3"),
		}); err != nil {
			return err
		}

		// Bastion: без SSH і публічного IP, доступ через SSM
		assume, err := iam.GetPolicyDocument(ctx, &iam.GetPolicyDocumentArgs{Statements: []iam.GetPolicyDocumentStatement{{
			Actions:    []string{"sts:AssumeRole"},
			Principals: []iam.GetPolicyDocumentStatementPrincipal{{Type: "Service", Identifiers: []string{"ec2.amazonaws.com"}}},
		}}})
		if err != nil {
			return err
		}
		role, err := iam.NewRole(ctx, "bastion", &iam.RoleArgs{Name: pulumi.String(name + "-bastion"), AssumeRolePolicy: pulumi.String(assume.Json)})
		if err != nil {
			return err
		}
		if _, err = iam.NewRolePolicyAttachment(ctx, "bastion-ssm", &iam.RolePolicyAttachmentArgs{Role: role.Name, PolicyArn: pulumi.String("arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore")}); err != nil {
			return err
		}
		prof, err := iam.NewInstanceProfile(ctx, "bastion", &iam.InstanceProfileArgs{Name: pulumi.String(name + "-bastion"), Role: role.Name})
		if err != nil {
			return err
		}
		sg, err := ec2.NewSecurityGroup(ctx, "bastion", &ec2.SecurityGroupArgs{
			Name: pulumi.String(name + "-bastion"), Description: pulumi.String("No inbound; access via SSM"), VpcId: vpc.ID(),
			Egress: ec2.SecurityGroupEgressArray{&ec2.SecurityGroupEgressArgs{Protocol: pulumi.String("-1"), FromPort: pulumi.Int(0), ToPort: pulumi.Int(0), CidrBlocks: pulumi.StringArray{pulumi.String("0.0.0.0/0")}}},
			Tags:   named(name + "-bastion"),
		})
		if err != nil {
			return err
		}
		ami, err := ssm.LookupParameter(ctx, &ssm.LookupParameterArgs{Name: "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64"})
		if err != nil {
			return err
		}
		bastion, err := ec2.NewInstance(ctx, "bastion", &ec2.InstanceArgs{
			Ami: pulumi.String(ami.Value), InstanceType: pulumi.String("t3.micro"), SubnetId: priv[0].ID(),
			VpcSecurityGroupIds: pulumi.StringArray{sg.ID()}, IamInstanceProfile: prof.Name, AssociatePublicIpAddress: pulumi.Bool(false),
			MetadataOptions: &ec2.InstanceMetadataOptionsArgs{HttpEndpoint: pulumi.String("enabled"), HttpTokens: pulumi.String("required"), HttpPutResponseHopLimit: pulumi.Int(1)},
			RootBlockDevice: &ec2.InstanceRootBlockDeviceArgs{Encrypted: pulumi.Bool(true), VolumeSize: pulumi.Int(12), VolumeType: pulumi.String("gp3")},
			Tags:            named(name + "-bastion"),
		}, pulumi.IgnoreChanges([]string{"ami"}))
		if err != nil {
			return err
		}

		// 20-data: CMK, S3 з шифруванням, ECR
		key, err := kms.NewKey(ctx, "data", &kms.KeyArgs{Description: pulumi.String(name + " data encryption (CMEK-style)"), DeletionWindowInDays: pulumi.Int(7), EnableKeyRotation: pulumi.Bool(true)})
		if err != nil {
			return err
		}
		for _, b := range []string{"mlflow", "telemetry", "airflow"} {
			bk, err := s3.NewBucket(ctx, "bucket-"+b, &s3.BucketArgs{Bucket: pulumi.String(name + "-" + b + "-886312445846-pulumi"), ForceDestroy: pulumi.Bool(true), Tags: tags})
			if err != nil {
				return err
			}
			if _, err = s3.NewBucketServerSideEncryptionConfiguration(ctx, "enc-"+b, &s3.BucketServerSideEncryptionConfigurationArgs{
				Bucket: bk.ID(),
				Rules: s3.BucketServerSideEncryptionConfigurationRuleArray{&s3.BucketServerSideEncryptionConfigurationRuleArgs{
					ApplyServerSideEncryptionByDefault: &s3.BucketServerSideEncryptionConfigurationRuleApplyServerSideEncryptionByDefaultArgs{SseAlgorithm: pulumi.String("aws:kms"), KmsMasterKeyId: key.Arn},
					BucketKeyEnabled:                   pulumi.Bool(true),
				}},
			}); err != nil {
				return err
			}
			if _, err = s3.NewBucketPublicAccessBlock(ctx, "pab-"+b, &s3.BucketPublicAccessBlockArgs{
				Bucket: bk.ID(), BlockPublicAcls: pulumi.Bool(true), BlockPublicPolicy: pulumi.Bool(true), IgnorePublicAcls: pulumi.Bool(true), RestrictPublicBuckets: pulumi.Bool(true),
			}); err != nil {
				return err
			}
		}
		if _, err = ecr.NewRepository(ctx, "demo", &ecr.RepositoryArgs{
			Name: pulumi.String(name + "/demo-api-pulumi"), ImageTagMutability: pulumi.String("IMMUTABLE"), ForceDelete: pulumi.Bool(true),
			EncryptionConfigurations:   ecr.RepositoryEncryptionConfigurationArray{&ecr.RepositoryEncryptionConfigurationArgs{EncryptionType: pulumi.String("KMS"), KmsKey: key.Arn}},
			ImageScanningConfiguration: &ecr.RepositoryImageScanningConfigurationArgs{ScanOnPush: pulumi.Bool(true)},
		}); err != nil {
			return err
		}

		ctx.Export("vpcId", vpc.ID())
		ctx.Export("bastionId", bastion.ID())
		return nil
	})
}

func strPtr(s string) *string { return &s }

func itoa(i int) string {
	if i < 10 {
		return string(rune('0' + i))
	}
	return itoa(i/10) + string(rune('0'+i%10))
}

func withTag(m pulumi.StringMap, k, v string) pulumi.StringMap {
	m[k] = pulumi.String(v)
	return m
}
