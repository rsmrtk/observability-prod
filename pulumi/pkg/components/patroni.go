package components

import (
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ec2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ssm"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/vpc"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type PatroniNode struct {
	Type   string
	Subnet int    // індекс приватної підмережі
	Group  string // db | monitoring (група в Ansible)
}

type PatroniArgs struct {
	Name      string
	VpcID     pulumi.StringInput
	VpcCidr   pulumi.StringInput
	SsmBucket pulumi.StringInput // бакет для файлів Ansible-з'єднання через SSM
	KmsKeyArn pulumi.StringInput
	Nodes     map[string]PatroniNode
}

// PatroniNodes: db1, db2 (Postgres+Patroni+etcd) і mon1 (третій член etcd + HAProxy). Керуються Ansible через SSM.
type PatroniNodes struct {
	pulumi.ResourceState
	Instances map[string]*ec2.Instance
}

func NewPatroniNodes(ctx *pulumi.Context, name string, args *PatroniArgs, subnets []pulumi.StringInput, opts ...pulumi.ResourceOption) (*PatroniNodes, error) {
	c := &PatroniNodes{Instances: map[string]*ec2.Instance{}}
	if err := ctx.RegisterComponentResource("prodsim:platform:PatroniNodes", name, c, opts...); err != nil {
		return nil, err
	}
	parent := pulumi.Parent(c)

	trust, err := trustFor(ctx, "ec2.amazonaws.com")
	if err != nil {
		return nil, err
	}
	role, err := iam.NewRole(ctx, name, &iam.RoleArgs{AssumeRolePolicy: pulumi.String(trust)}, parent)
	if err != nil {
		return nil, err
	}
	if _, err = iam.NewRolePolicyAttachment(ctx, name+"-ssm", &iam.RolePolicyAttachmentArgs{Role: role.Name, PolicyArn: pulumi.String("arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore")}, parent); err != nil {
		return nil, err
	}
	pol := pulumi.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:GetObject","s3:PutObject","s3:DeleteObject","s3:ListBucket","s3:GetBucketLocation"],"Resource":["arn:aws:s3:::%s","arn:aws:s3:::%s/*"]},{"Effect":"Allow","Action":["kms:Decrypt","kms:GenerateDataKey"],"Resource":"%s"}]}`, args.SsmBucket, args.SsmBucket, args.KmsKeyArn)
	if _, err = iam.NewRolePolicy(ctx, name+"-ansible-bucket", &iam.RolePolicyArgs{Role: role.ID(), Policy: pol}, parent); err != nil {
		return nil, err
	}
	prof, err := iam.NewInstanceProfile(ctx, name, &iam.InstanceProfileArgs{Role: role.Name}, parent)
	if err != nil {
		return nil, err
	}

	sg, err := ec2.NewSecurityGroup(ctx, name, &ec2.SecurityGroupArgs{
		VpcId: args.VpcID, Description: pulumi.String("Patroni/etcd/HAProxy within the group; VPC clients on 5000/5001"),
		Egress: ec2.SecurityGroupEgressArray{&ec2.SecurityGroupEgressArgs{Protocol: pulumi.String("-1"), FromPort: pulumi.Int(0), ToPort: pulumi.Int(0), CidrBlocks: pulumi.StringArray{pulumi.String("0.0.0.0/0")}}},
		Tags:   nameTag(args.Name+"-patroni", nil),
	}, parent)
	if err != nil {
		return nil, err
	}
	if _, err = vpc.NewSecurityGroupIngressRule(ctx, name+"-self", &vpc.SecurityGroupIngressRuleArgs{SecurityGroupId: sg.ID(), ReferencedSecurityGroupId: sg.ID(), IpProtocol: pulumi.String("-1")}, parent); err != nil {
		return nil, err
	}
	for _, port := range []int{5000, 5001, 8405} {
		if _, err = vpc.NewSecurityGroupIngressRule(ctx, name+"-haproxy-"+itoa(port), &vpc.SecurityGroupIngressRuleArgs{
			SecurityGroupId: sg.ID(), CidrIpv4: args.VpcCidr, IpProtocol: pulumi.String("tcp"), FromPort: pulumi.Int(port), ToPort: pulumi.Int(port),
		}, parent); err != nil {
			return nil, err
		}
	}

	ami, err := ssm.LookupParameter(ctx, &ssm.LookupParameterArgs{Name: "/aws/service/canonical/ubuntu/server/24.04/stable/current/amd64/hvm/ebs-gp3/ami-id"})
	if err != nil {
		return nil, err
	}
	for n, nd := range args.Nodes {
		inst, err := ec2.NewInstance(ctx, name+"-"+n, &ec2.InstanceArgs{
			Ami: pulumi.String(ami.Value), InstanceType: pulumi.String(nd.Type), SubnetId: subnets[nd.Subnet],
			VpcSecurityGroupIds: pulumi.StringArray{sg.ID()}, IamInstanceProfile: prof.Name, AssociatePublicIpAddress: pulumi.Bool(false),
			MetadataOptions: &ec2.InstanceMetadataOptionsArgs{HttpEndpoint: pulumi.String("enabled"), HttpTokens: pulumi.String("required"), HttpPutResponseHopLimit: pulumi.Int(1)},
			RootBlockDevice: &ec2.InstanceRootBlockDeviceArgs{Encrypted: pulumi.Bool(true), VolumeSize: pulumi.Int(20), VolumeType: pulumi.String("gp3")},
			Tags:            nameTag(args.Name+"-"+n, map[string]string{"Role": nd.Group, "Node": n}),
		}, parent, pulumi.IgnoreChanges([]string{"ami"}))
		if err != nil {
			return nil, err
		}
		c.Instances[n] = inst
	}
	return c, ctx.RegisterResourceOutputs(c, pulumi.Map{})
}
