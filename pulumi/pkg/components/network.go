package components

import (
	"fmt"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/cloudwatch"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ec2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// NetworkArgs: інтерфейс компонента. Усе, що змінюється між оточеннями, але нічого зайвого.
type NetworkArgs struct {
	Name               string
	Region             string
	Cidr               string
	AZs                []string // рівно дві
	EnableECREndpoints bool     // interface endpoints коштують ~$0.04/год на AZ
	FlowLogRetention   int
}

// Network: VPC, 2 публічні + 2 приватні підмережі, один NAT, S3 gateway endpoint, flow logs.
type Network struct {
	pulumi.ResourceState

	VpcID               pulumi.StringOutput
	VpcCidr             pulumi.StringOutput
	PrivateSubnetIDs    pulumi.StringArrayOutput
	PublicSubnetIDs     pulumi.StringArrayOutput
	PrivateRouteTableID pulumi.StringOutput
}

func NewNetwork(ctx *pulumi.Context, name string, args *NetworkArgs, opts ...pulumi.ResourceOption) (*Network, error) {
	if len(args.AZs) != 2 {
		return nil, fmt.Errorf("network %s: потрібні рівно 2 AZ, отримано %d", name, len(args.AZs))
	}
	c := &Network{}
	if err := ctx.RegisterComponentResource("prodsim:network:Network", name, c, opts...); err != nil {
		return nil, err
	}
	parent := pulumi.Parent(c)

	vpc, err := ec2.NewVpc(ctx, name, &ec2.VpcArgs{
		CidrBlock: pulumi.String(args.Cidr), EnableDnsSupport: pulumi.Bool(true), EnableDnsHostnames: pulumi.Bool(true),
		Tags: nameTag(args.Name, nil),
	}, parent)
	if err != nil {
		return nil, err
	}
	igw, err := ec2.NewInternetGateway(ctx, name, &ec2.InternetGatewayArgs{VpcId: vpc.ID(), Tags: nameTag(args.Name, nil)}, parent)
	if err != nil {
		return nil, err
	}

	var pub, priv []*ec2.Subnet
	for i, az := range args.AZs {
		pc, err := SubnetCIDR(args.Cidr, 8, 101+i)
		if err != nil {
			return nil, err
		}
		qc, err := SubnetCIDR(args.Cidr, 8, 1+i)
		if err != nil {
			return nil, err
		}
		p, err := ec2.NewSubnet(ctx, fmt.Sprintf("%s-public-%d", name, i), &ec2.SubnetArgs{
			VpcId: vpc.ID(), AvailabilityZone: pulumi.String(az), CidrBlock: pulumi.String(pc),
			Tags: nameTag(fmt.Sprintf("%s-public-%d", args.Name, i), map[string]string{"kubernetes.io/role/elb": "1"}),
		}, parent)
		if err != nil {
			return nil, err
		}
		q, err := ec2.NewSubnet(ctx, fmt.Sprintf("%s-private-%d", name, i), &ec2.SubnetArgs{
			VpcId: vpc.ID(), AvailabilityZone: pulumi.String(az), CidrBlock: pulumi.String(qc),
			Tags: nameTag(fmt.Sprintf("%s-private-%d", args.Name, i), map[string]string{"kubernetes.io/role/internal-elb": "1"}),
		}, parent)
		if err != nil {
			return nil, err
		}
		pub, priv = append(pub, p), append(priv, q)
	}

	// Один NAT на обидві AZ: дешево, ціна: падіння AZ з NAT ламає egress з другої (вправа в exercises)
	eip, err := ec2.NewEip(ctx, name+"-nat", &ec2.EipArgs{Domain: pulumi.String("vpc"), Tags: nameTag(args.Name+"-nat", nil)}, parent)
	if err != nil {
		return nil, err
	}
	nat, err := ec2.NewNatGateway(ctx, name, &ec2.NatGatewayArgs{AllocationId: eip.ID(), SubnetId: pub[0].ID(), Tags: nameTag(args.Name, nil)},
		parent, pulumi.DependsOn([]pulumi.Resource{igw}))
	if err != nil {
		return nil, err
	}

	pubRT, err := ec2.NewRouteTable(ctx, name+"-public", &ec2.RouteTableArgs{
		VpcId:  vpc.ID(),
		Routes: ec2.RouteTableRouteArray{&ec2.RouteTableRouteArgs{CidrBlock: pulumi.String("0.0.0.0/0"), GatewayId: igw.ID()}},
		Tags:   nameTag(args.Name+"-public", nil),
	}, parent)
	if err != nil {
		return nil, err
	}
	privRT, err := ec2.NewRouteTable(ctx, name+"-private", &ec2.RouteTableArgs{
		VpcId:  vpc.ID(),
		Routes: ec2.RouteTableRouteArray{&ec2.RouteTableRouteArgs{CidrBlock: pulumi.String("0.0.0.0/0"), NatGatewayId: nat.ID()}},
		Tags:   nameTag(args.Name+"-private", nil),
	}, parent)
	if err != nil {
		return nil, err
	}
	for i := range args.AZs {
		if _, err = ec2.NewRouteTableAssociation(ctx, fmt.Sprintf("%s-public-%d", name, i), &ec2.RouteTableAssociationArgs{SubnetId: pub[i].ID(), RouteTableId: pubRT.ID()}, parent); err != nil {
			return nil, err
		}
		if _, err = ec2.NewRouteTableAssociation(ctx, fmt.Sprintf("%s-private-%d", name, i), &ec2.RouteTableAssociationArgs{SubnetId: priv[i].ID(), RouteTableId: privRT.ID()}, parent); err != nil {
			return nil, err
		}
	}

	// Безкоштовний S3 gateway endpoint: трафік до S3 не йде через NAT
	if _, err = ec2.NewVpcEndpoint(ctx, name+"-s3", &ec2.VpcEndpointArgs{
		VpcId: vpc.ID(), ServiceName: pulumi.Sprintf("com.amazonaws.%s.s3", args.Region), VpcEndpointType: pulumi.String("Gateway"),
		RouteTableIds: pulumi.StringArray{privRT.ID()}, Tags: nameTag(args.Name+"-s3", nil),
	}, parent); err != nil {
		return nil, err
	}

	if args.EnableECREndpoints {
		sg, err := ec2.NewSecurityGroup(ctx, name+"-endpoints", &ec2.SecurityGroupArgs{
			VpcId: vpc.ID(), Description: pulumi.String("HTTPS from VPC to interface endpoints"),
			Ingress: ec2.SecurityGroupIngressArray{&ec2.SecurityGroupIngressArgs{Protocol: pulumi.String("tcp"), FromPort: pulumi.Int(443), ToPort: pulumi.Int(443), CidrBlocks: pulumi.StringArray{pulumi.String(args.Cidr)}}},
			Tags:    nameTag(args.Name+"-endpoints", nil),
		}, parent)
		if err != nil {
			return nil, err
		}
		for _, svc := range []string{"ecr.api", "ecr.dkr"} {
			if _, err = ec2.NewVpcEndpoint(ctx, name+"-"+svc, &ec2.VpcEndpointArgs{
				VpcId: vpc.ID(), ServiceName: pulumi.Sprintf("com.amazonaws.%s.%s", args.Region, svc), VpcEndpointType: pulumi.String("Interface"),
				SubnetIds: pulumi.StringArray{priv[0].ID(), priv[1].ID()}, SecurityGroupIds: pulumi.StringArray{sg.ID()}, PrivateDnsEnabled: pulumi.Bool(true),
				Tags: nameTag(args.Name+"-"+svc, nil),
			}, parent); err != nil {
				return nil, err
			}
		}
	}

	// Flow logs: основа для розбору мережевих інцидентів
	lg, err := cloudwatch.NewLogGroup(ctx, name+"-flow", &cloudwatch.LogGroupArgs{RetentionInDays: pulumi.Int(args.FlowLogRetention)}, parent)
	if err != nil {
		return nil, err
	}
	assume, err := iam.GetPolicyDocument(ctx, &iam.GetPolicyDocumentArgs{Statements: []iam.GetPolicyDocumentStatement{{
		Actions:    []string{"sts:AssumeRole"},
		Principals: []iam.GetPolicyDocumentStatementPrincipal{{Type: "Service", Identifiers: []string{"vpc-flow-logs.amazonaws.com"}}},
	}}})
	if err != nil {
		return nil, err
	}
	flowRole, err := iam.NewRole(ctx, name+"-flow", &iam.RoleArgs{AssumeRolePolicy: pulumi.String(assume.Json)}, parent)
	if err != nil {
		return nil, err
	}
	if _, err = iam.NewRolePolicy(ctx, name+"-flow", &iam.RolePolicyArgs{Role: flowRole.ID(), Policy: lg.Arn.ApplyT(func(arn string) string {
		return fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["logs:CreateLogStream","logs:PutLogEvents","logs:DescribeLogStreams"],"Resource":"%s:*"}]}`, arn)
	}).(pulumi.StringOutput)}, parent); err != nil {
		return nil, err
	}
	if _, err = ec2.NewFlowLog(ctx, name, &ec2.FlowLogArgs{
		VpcId: vpc.ID(), TrafficType: pulumi.String("ALL"), LogDestination: lg.Arn, IamRoleArn: flowRole.Arn, MaxAggregationInterval: pulumi.Int(60),
	}, parent); err != nil {
		return nil, err
	}

	c.VpcID, c.VpcCidr = vpc.ID().ToStringOutput(), vpc.CidrBlock
	c.PrivateSubnetIDs = pulumi.All(priv[0].ID(), priv[1].ID()).ApplyT(func(v []interface{}) []string {
		return []string{string(v[0].(pulumi.ID)), string(v[1].(pulumi.ID))}
	}).(pulumi.StringArrayOutput)
	c.PublicSubnetIDs = pulumi.All(pub[0].ID(), pub[1].ID()).ApplyT(func(v []interface{}) []string {
		return []string{string(v[0].(pulumi.ID)), string(v[1].(pulumi.ID))}
	}).(pulumi.StringArrayOutput)
	c.PrivateRouteTableID = privRT.ID().ToStringOutput()

	if err := ctx.RegisterResourceOutputs(c, pulumi.Map{"vpcId": c.VpcID, "privateSubnetIds": c.PrivateSubnetIDs}); err != nil {
		return nil, err
	}
	return c, nil
}
