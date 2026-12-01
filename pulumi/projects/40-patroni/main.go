package main

import (
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"prodsim/pkg/components"
	"prodsim/pkg/config"
	"prodsim/pkg/refs"
)

type patroniConfig struct{}

func (patroniConfig) Validate() error { return nil }

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		base, err := config.LoadBase(ctx)
		if err != nil {
			return err
		}
		net, err := refs.NewNetwork(ctx, base.Org, ctx.Stack())
		if err != nil {
			return err
		}
		data, err := refs.NewData(ctx, base.Org, ctx.Stack())
		if err != nil {
			return err
		}
		prov, err := aws.NewProvider(ctx, "aws", &aws.ProviderArgs{
			Region: pulumi.String(base.Region), DefaultTags: &aws.ProviderDefaultTagsArgs{Tags: pulumi.ToStringMap(base.Tags("patroni"))},
		})
		if err != nil {
			return err
		}
		subnets := []pulumi.StringInput{net.PrivateSubnets.Index(pulumi.Int(0)), net.PrivateSubnets.Index(pulumi.Int(1))}
		nodes, err := components.NewPatroniNodes(ctx, "patroni", &components.PatroniArgs{
			Name: base.Name, VpcID: net.VpcID, VpcCidr: net.VpcCidr,
			SsmBucket: data.BucketNames["airflow"], KmsKeyArn: data.KmsKeyArn,
			Nodes: map[string]components.PatroniNode{
				"db1": {Type: "t3.small", Subnet: 0, Group: "db"}, "db2": {Type: "t3.small", Subnet: 1, Group: "db"}, "mon1": {Type: "t3.micro", Subnet: 0, Group: "monitoring"},
			},
		}, subnets, pulumi.Providers(prov))
		if err != nil {
			return err
		}
		out := pulumi.Map{}
		for n, i := range nodes.Instances {
			out[n] = pulumi.Map{"id": i.ID(), "ip": i.PrivateIp}
		}
		ctx.Export("nodes", out)
		return nil
	})
}
