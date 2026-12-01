package main

import (
	"fmt"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/vpc"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"

	"prodsim/pkg/components"
	"prodsim/pkg/config"
	"prodsim/pkg/refs"
)

type clusterConfig struct {
	K8sVersion   string   `json:"k8sVersion"`
	AdminCidr    string   `json:"adminCidr"` // твій IP/32: ставиться через `pulumi config set`, не в git
	NodeTypes    []string `json:"nodeTypes"`
	CapacityType string   `json:"capacityType"`
	Min          int      `json:"min"`
	Desired      int      `json:"desired"`
	Max          int      `json:"max"`
}

func (c clusterConfig) Validate() error {
	if c.AdminCidr == "" || c.AdminCidr == "0.0.0.0/0" {
		return fmt.Errorf("adminCidr має бути конкретним CIDR, не порожнім і не 0.0.0.0/0 (pulumi config set --path cluster.adminCidr <ip>/32)")
	}
	if c.Min > c.Desired || c.Desired > c.Max {
		return fmt.Errorf("очікується min <= desired <= max")
	}
	return nil
}

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		base, err := config.LoadBase(ctx)
		if err != nil {
			return err
		}
		cc, err := config.Load(ctx, "cluster", clusterConfig{K8sVersion: "1.34", NodeTypes: []string{"m7i-flex.large"}, CapacityType: "SPOT", Min: 2, Desired: 3, Max: 4})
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
			Region: pulumi.String(base.Region), DefaultTags: &aws.ProviderDefaultTagsArgs{Tags: pulumi.ToStringMap(base.Tags("cluster"))},
		})
		if err != nil {
			return err
		}

		bucketRole := func(ns, sa, bucket string) components.PodRole {
			return components.PodRole{Namespace: ns, Account: sa, Policy: components.BucketRW(data.BucketArns[bucket], data.KmsKeyArn)}
		}
		cl, err := components.NewCluster(ctx, "eks", &components.ClusterArgs{
			Name: base.Name, K8sVersion: cc.K8sVersion, SubnetIDs: net.PrivateSubnets, AdminCidr: cc.AdminCidr,
			NodeTypes: cc.NodeTypes, CapacityType: cc.CapacityType, Min: cc.Min, Des: cc.Desired, Max: cc.Max,
			PodRoles: map[string]components.PodRole{
				"lbc":                {Namespace: "kube-system", Account: "aws-load-balancer-controller", Policy: components.Static(components.LBCPolicy)},
				"ebs-csi":            {Namespace: "kube-system", Account: "ebs-csi-controller-sa", Policy: components.Static(components.EbsCSIPolicy), Addon: true},
				"cluster-autoscaler": {Namespace: "kube-system", Account: "cluster-autoscaler", Policy: components.Static(components.AutoscalerPolicy)},
				"external-secrets":   {Namespace: "external-secrets", Account: "external-secrets", Policy: components.SecretRead(data.RdsSecretArn, data.KmsKeyArn)},
				"mlflow":             bucketRole("mlflow", "mlflow", "mlflow"),
				"tempo":              bucketRole("observability", "tempo", "telemetry"),
				"loki":               bucketRole("observability", "loki", "telemetry"),
				"airflow":            bucketRole("airflow", "airflow", "airflow"),
			},
		}, pulumi.Providers(prov))
		if err != nil {
			return err
		}

		// Вузли ходять у RDS
		if _, err = vpc.NewSecurityGroupIngressRule(ctx, "rds-from-cluster", &vpc.SecurityGroupIngressRuleArgs{
			SecurityGroupId: data.RdsSgID, ReferencedSecurityGroupId: cl.SgID, IpProtocol: pulumi.String("tcp"), FromPort: pulumi.Int(5432), ToPort: pulumi.Int(5432),
		}, pulumi.Provider(prov)); err != nil {
			return err
		}

		ctx.Export("clusterName", cl.Name)
		ctx.Export("clusterEndpoint", cl.Endpoint)
		ctx.Export("clusterCa", cl.CA)
		ctx.Export("clusterSgId", cl.SgID)
		return nil
	})
}
