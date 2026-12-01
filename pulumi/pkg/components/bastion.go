package components

import (
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ec2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ssm"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type BastionArgs struct {
	Name         string
	VpcID        pulumi.StringInput
	SubnetID     pulumi.StringInput
	InstanceType string
}

// Bastion: без SSH, без публічного IP, IMDSv2 з hop limit 1; доступ лише через SSM Session Manager.
type Bastion struct {
	pulumi.ResourceState
	InstanceID pulumi.StringOutput
	SgID       pulumi.StringOutput
}

func NewBastion(ctx *pulumi.Context, name string, args *BastionArgs, opts ...pulumi.ResourceOption) (*Bastion, error) {
	c := &Bastion{}
	if err := ctx.RegisterComponentResource("prodsim:network:Bastion", name, c, opts...); err != nil {
		return nil, err
	}
	parent := pulumi.Parent(c)

	assume, err := iam.GetPolicyDocument(ctx, &iam.GetPolicyDocumentArgs{Statements: []iam.GetPolicyDocumentStatement{{
		Actions:    []string{"sts:AssumeRole"},
		Principals: []iam.GetPolicyDocumentStatementPrincipal{{Type: "Service", Identifiers: []string{"ec2.amazonaws.com"}}},
	}}})
	if err != nil {
		return nil, err
	}
	role, err := iam.NewRole(ctx, name, &iam.RoleArgs{AssumeRolePolicy: pulumi.String(assume.Json)}, parent)
	if err != nil {
		return nil, err
	}
	if _, err = iam.NewRolePolicyAttachment(ctx, name+"-ssm", &iam.RolePolicyAttachmentArgs{Role: role.Name, PolicyArn: pulumi.String("arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore")}, parent); err != nil {
		return nil, err
	}
	prof, err := iam.NewInstanceProfile(ctx, name, &iam.InstanceProfileArgs{Role: role.Name}, parent)
	if err != nil {
		return nil, err
	}
	sg, err := ec2.NewSecurityGroup(ctx, name, &ec2.SecurityGroupArgs{
		VpcId: args.VpcID, Description: pulumi.String("No inbound; access via SSM"),
		Egress: ec2.SecurityGroupEgressArray{&ec2.SecurityGroupEgressArgs{Protocol: pulumi.String("-1"), FromPort: pulumi.Int(0), ToPort: pulumi.Int(0), CidrBlocks: pulumi.StringArray{pulumi.String("0.0.0.0/0")}}},
		Tags:   nameTag(args.Name+"-bastion", nil),
	}, parent)
	if err != nil {
		return nil, err
	}
	ami, err := ssm.LookupParameter(ctx, &ssm.LookupParameterArgs{Name: "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-x86_64"})
	if err != nil {
		return nil, err
	}
	inst, err := ec2.NewInstance(ctx, name, &ec2.InstanceArgs{
		Ami: pulumi.String(ami.Value), InstanceType: pulumi.String(args.InstanceType), SubnetId: args.SubnetID,
		VpcSecurityGroupIds: pulumi.StringArray{sg.ID()}, IamInstanceProfile: prof.Name, AssociatePublicIpAddress: pulumi.Bool(false),
		MetadataOptions: &ec2.InstanceMetadataOptionsArgs{HttpEndpoint: pulumi.String("enabled"), HttpTokens: pulumi.String("required"), HttpPutResponseHopLimit: pulumi.Int(1)},
		RootBlockDevice: &ec2.InstanceRootBlockDeviceArgs{Encrypted: pulumi.Bool(true), VolumeSize: pulumi.Int(12), VolumeType: pulumi.String("gp3")},
		Tags:            nameTag(args.Name+"-bastion", map[string]string{"Role": "bastion"}),
	}, parent, pulumi.IgnoreChanges([]string{"ami"})) // новий AMI не має перестворювати бастіон
	if err != nil {
		return nil, err
	}
	c.InstanceID, c.SgID = inst.ID().ToStringOutput(), sg.ID().ToStringOutput()
	if err := ctx.RegisterResourceOutputs(c, pulumi.Map{"instanceId": c.InstanceID, "sgId": c.SgID}); err != nil {
		return nil, err
	}
	return c, nil
}
