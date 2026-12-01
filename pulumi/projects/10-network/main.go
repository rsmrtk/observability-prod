package main

import (
	"fmt"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"prodsim/pkg/components"
	"prodsim/pkg/config"
)

type networkConfig struct {
	VpcCidr            string `json:"vpcCidr"`
	EnableECREndpoints bool   `json:"enableEcrEndpoints"`
	BastionType        string `json:"bastionType"`
}

func (c networkConfig) Validate() error {
	if c.VpcCidr == "" || c.BastionType == "" {
		return fmt.Errorf("vpcCidr і bastionType обов'язкові")
	}
	return nil
}

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		base, err := config.LoadBase(ctx)
		if err != nil {
			return err
		}
		nc, err := config.Load(ctx, "network", networkConfig{VpcCidr: "10.40.0.0/16", BastionType: "t3.micro"})
		if err != nil {
			return err
		}

		prov, err := aws.NewProvider(ctx, "aws", &aws.ProviderArgs{
			Region: pulumi.String(base.Region), DefaultTags: &aws.ProviderDefaultTagsArgs{Tags: pulumi.ToStringMap(base.Tags("network"))},
		})
		if err != nil {
			return err
		}
		azs, err := aws.GetAvailabilityZones(ctx, &aws.GetAvailabilityZonesArgs{State: strPtr("available")}, pulumi.Provider(prov))
		if err != nil {
			return err
		}

		net, err := components.NewNetwork(ctx, "net", &components.NetworkArgs{
			Name: base.Name, Region: base.Region, Cidr: nc.VpcCidr, AZs: azs.Names[:2], EnableECREndpoints: nc.EnableECREndpoints, FlowLogRetention: 3,
		}, pulumi.Providers(prov))
		if err != nil {
			return err
		}
		bastion, err := components.NewBastion(ctx, "bastion", &components.BastionArgs{
			Name: base.Name, VpcID: net.VpcID, SubnetID: net.PrivateSubnetIDs.Index(pulumi.Int(0)), InstanceType: nc.BastionType,
		}, pulumi.Providers(prov), pulumi.Parent(net))
		if err != nil {
			return err
		}

		ctx.Export("vpcId", net.VpcID)
		ctx.Export("vpcCidr", net.VpcCidr)
		ctx.Export("privateSubnetIds", net.PrivateSubnetIDs)
		ctx.Export("publicSubnetIds", net.PublicSubnetIDs)
		ctx.Export("privateRouteTableIds", pulumi.StringArray{net.PrivateRouteTableID})
		ctx.Export("bastionId", bastion.InstanceID)
		ctx.Export("bastionSgId", bastion.SgID)
		return nil
	})
}

func strPtr(s string) *string { return &s }
