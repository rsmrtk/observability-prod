// Package refs: типізовані обгортки над StackReference. Верхні шари читають outputs нижніх
// лише тут, рядкових ключів по коду немає. Нижні шари про верхні не знають.
package refs

import (
	"fmt"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

func stackName(org, project, stack string) string {
	return fmt.Sprintf("%s/%s/%s", org, project, stack)
}

func strs(o pulumi.AnyOutput) pulumi.StringArrayOutput {
	return o.ApplyT(func(v interface{}) []string {
		var out []string
		if arr, ok := v.([]interface{}); ok {
			for _, x := range arr {
				out = append(out, fmt.Sprint(x))
			}
		}
		return out
	}).(pulumi.StringArrayOutput)
}

func str(o pulumi.AnyOutput) pulumi.StringOutput {
	return o.ApplyT(func(v interface{}) string { return fmt.Sprint(v) }).(pulumi.StringOutput)
}

// Network ← проєкт 10-network.
type Network struct {
	VpcID, VpcCidr, BastionSgID, BastionID            pulumi.StringOutput
	PrivateSubnets, PublicSubnets, PrivateRouteTables pulumi.StringArrayOutput
}

func NewNetwork(ctx *pulumi.Context, org, stack string) (*Network, error) {
	r, err := pulumi.NewStackReference(ctx, stackName(org, "prod-sim-network", stack), nil)
	if err != nil {
		return nil, err
	}
	return &Network{
		VpcID: str(r.GetOutput(pulumi.String("vpcId"))), VpcCidr: str(r.GetOutput(pulumi.String("vpcCidr"))),
		BastionSgID: str(r.GetOutput(pulumi.String("bastionSgId"))), BastionID: str(r.GetOutput(pulumi.String("bastionId"))),
		PrivateSubnets: strs(r.GetOutput(pulumi.String("privateSubnetIds"))), PublicSubnets: strs(r.GetOutput(pulumi.String("publicSubnetIds"))),
		PrivateRouteTables: strs(r.GetOutput(pulumi.String("privateRouteTableIds"))),
	}, nil
}

// Data ← проєкт 20-data.
type Data struct {
	KmsKeyArn, RdsEndpoint, RdsSecretArn, RdsSgID, EcrDemoURL, EcrMlflowURL, GithubRoleArn pulumi.StringOutput
	BucketArns                                                                             map[string]pulumi.StringOutput
	BucketNames                                                                            map[string]pulumi.StringOutput
}

func NewData(ctx *pulumi.Context, org, stack string) (*Data, error) {
	r, err := pulumi.NewStackReference(ctx, stackName(org, "prod-sim-data", stack), nil)
	if err != nil {
		return nil, err
	}
	d := &Data{
		KmsKeyArn: str(r.GetOutput(pulumi.String("kmsKeyArn"))), RdsEndpoint: str(r.GetOutput(pulumi.String("rdsEndpoint"))),
		RdsSecretArn: str(r.GetOutput(pulumi.String("rdsSecretArn"))), RdsSgID: str(r.GetOutput(pulumi.String("rdsSgId"))),
		EcrDemoURL: str(r.GetOutput(pulumi.String("ecrDemoUrl"))), EcrMlflowURL: str(r.GetOutput(pulumi.String("ecrMlflowUrl"))),
		GithubRoleArn: str(r.GetOutput(pulumi.String("githubRoleArn"))),
		BucketArns:    map[string]pulumi.StringOutput{}, BucketNames: map[string]pulumi.StringOutput{},
	}
	for _, b := range []string{"mlflow", "telemetry", "airflow"} {
		d.BucketArns[b] = str(r.GetOutput(pulumi.String("bucketArn-" + b)))
		d.BucketNames[b] = str(r.GetOutput(pulumi.String("bucketName-" + b)))
	}
	return d, nil
}

// Cluster ← проєкт 30-cluster.
type Cluster struct {
	Name, Endpoint, CertAuthority, SecurityGroupID pulumi.StringOutput
	PodRoleArns                                    map[string]pulumi.StringOutput
}

func NewCluster(ctx *pulumi.Context, org, stack string) (*Cluster, error) {
	r, err := pulumi.NewStackReference(ctx, stackName(org, "prod-sim-cluster", stack), nil)
	if err != nil {
		return nil, err
	}
	return &Cluster{
		Name: str(r.GetOutput(pulumi.String("clusterName"))), Endpoint: str(r.GetOutput(pulumi.String("clusterEndpoint"))),
		CertAuthority: str(r.GetOutput(pulumi.String("clusterCa"))), SecurityGroupID: str(r.GetOutput(pulumi.String("clusterSgId"))),
	}, nil
}
