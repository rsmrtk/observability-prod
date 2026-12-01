package tests

import (
	"fmt"
	"sync"
	"testing"

	"github.com/pulumi/pulumi/sdk/v3/go/common/resource"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/stretchr/testify/assert"

	"prodsim/pkg/components"
	"prodsim/pkg/config"
)

type mocks struct {
	mu  sync.Mutex
	res map[string][]resource.PropertyMap // тип → входи
}

func (m *mocks) NewResource(a pulumi.MockResourceArgs) (string, resource.PropertyMap, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.res == nil {
		m.res = map[string][]resource.PropertyMap{}
	}
	m.res[a.TypeToken] = append(m.res[a.TypeToken], a.Inputs)
	out := a.Inputs.Copy()
	out["arn"] = resource.NewStringProperty("arn:aws:mock:::" + a.Name)
	if a.TypeToken == "aws:rds/instance:Instance" {
		// справжній AWS повертає масив секретів майстер-користувача
		out["masterUserSecrets"] = resource.NewArrayProperty([]resource.PropertyValue{
			resource.NewObjectProperty(resource.PropertyMap{"secretArn": resource.NewStringProperty("arn:aws:secretsmanager:mock:secret")}),
		})
		out["address"] = resource.NewStringProperty("db.mock.rds.amazonaws.com")
	}
	return a.Name + "_id", out, nil
}

func (m *mocks) Call(a pulumi.MockCallArgs) (resource.PropertyMap, error) {
	switch a.Token {
	case "aws:iam/getPolicyDocument:getPolicyDocument":
		return resource.PropertyMap{"json": resource.NewStringProperty(`{"Version":"2012-10-17","Statement":[]}`)}, nil
	case "aws:ssm/getParameter:getParameter":
		return resource.PropertyMap{"value": resource.NewStringProperty("ami-0123456789abcdef0")}, nil
	}
	return resource.PropertyMap{}, nil
}

func TestNetwork_TwoAZsAndSingleNat(t *testing.T) {
	m := &mocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		_, err := components.NewNetwork(ctx, "net", &components.NetworkArgs{
			Name: "t", Region: "eu-north-1", Cidr: "10.40.0.0/16", AZs: []string{"eu-north-1a", "eu-north-1b"}, FlowLogRetention: 3,
		})
		return err
	}, pulumi.WithMocks("proj", "stack", m))
	assert.NoError(t, err)
	assert.Len(t, m.res["aws:ec2/subnet:Subnet"], 4, "2 публічні + 2 приватні")
	assert.Len(t, m.res["aws:ec2/natGateway:NatGateway"], 1, "один NAT, не по одному на AZ")
	assert.Len(t, m.res["aws:ec2/vpcEndpoint:VpcEndpoint"], 1, "лише S3 gateway, ECR endpoints вимкнені")
	assert.Len(t, m.res["aws:ec2/flowLog:FlowLog"], 1)
}

func TestNetwork_ECREndpointsOptIn(t *testing.T) {
	m := &mocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		_, err := components.NewNetwork(ctx, "net", &components.NetworkArgs{
			Name: "t", Region: "eu-north-1", Cidr: "10.40.0.0/16", AZs: []string{"a", "b"}, EnableECREndpoints: true, FlowLogRetention: 3,
		})
		return err
	}, pulumi.WithMocks("proj", "stack", m))
	assert.NoError(t, err)
	assert.Len(t, m.res["aws:ec2/vpcEndpoint:VpcEndpoint"], 3, "S3 + ecr.api + ecr.dkr")
}

func TestNetwork_RejectsWrongAZCount(t *testing.T) {
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		_, err := components.NewNetwork(ctx, "net", &components.NetworkArgs{Name: "t", Cidr: "10.40.0.0/16", AZs: []string{"a"}})
		return err
	}, pulumi.WithMocks("proj", "stack", &mocks{}))
	assert.ErrorContains(t, err, "рівно 2 AZ")
}

func TestBastion_NoPublicIPAndIMDSv2(t *testing.T) {
	m := &mocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		_, err := components.NewBastion(ctx, "b", &components.BastionArgs{Name: "t", VpcID: pulumi.String("vpc-1"), SubnetID: pulumi.String("subnet-1"), InstanceType: "t3.micro"})
		return err
	}, pulumi.WithMocks("proj", "stack", m))
	assert.NoError(t, err)
	inst := m.res["aws:ec2/instance:Instance"]
	assert.Len(t, inst, 1)
	assert.Equal(t, false, inst[0]["associatePublicIpAddress"].V, "bastion без публічного IP")
	md := inst[0]["metadataOptions"].ObjectValue()
	assert.Equal(t, "required", md["httpTokens"].V, "IMDSv2 обов'язковий")
	assert.Equal(t, float64(1), md["httpPutResponseHopLimit"].V, "hop limit 1")
	sg := m.res["aws:ec2/securityGroup:SecurityGroup"]
	assert.Nil(t, sg[0]["ingress"].V, "жодних вхідних правил")
}

func TestCluster_SpotAndEncryptedSecretsAndPodIdentity(t *testing.T) {
	m := &mocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		_, err := components.NewCluster(ctx, "eks", &components.ClusterArgs{
			Name: "t", K8sVersion: "1.34", SubnetIDs: pulumi.ToStringArray([]string{"s1", "s2"}), AdminCidr: "1.2.3.4/32",
			NodeTypes: []string{"m7i-flex.large"}, CapacityType: "SPOT", Min: 2, Des: 3, Max: 4,
			PodRoles: map[string]components.PodRole{
				"lbc":     {Namespace: "kube-system", Account: "lbc", Policy: pulumi.String("{}")},
				"ebs-csi": {Namespace: "kube-system", Account: "ebs", Policy: pulumi.String("{}"), Addon: true},
			},
		})
		return err
	}, pulumi.WithMocks("proj", "stack", m))
	assert.NoError(t, err)
	ng := m.res["aws:eks/nodeGroup:NodeGroup"]
	assert.Len(t, ng, 1)
	assert.Equal(t, "SPOT", ng[0]["capacityType"].V)
	cl := m.res["aws:eks/cluster:Cluster"][0]
	assert.NotNil(t, cl["encryptionConfig"].V, "секрети k8s шифруються KMS")
	assert.Len(t, m.res["aws:eks/podIdentityAssociation:PodIdentityAssociation"], 1, "ebs-csi асоціація йде через addon")
	vpcCfg := cl["vpcConfig"].ObjectValue()
	assert.Equal(t, "1.2.3.4/32", vpcCfg["publicAccessCidrs"].ArrayValue()[0].V, "публічний API лише з admin CIDR")
}

func TestCluster_RejectsBadCapacityType(t *testing.T) {
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		_, err := components.NewCluster(ctx, "eks", &components.ClusterArgs{Name: "t", CapacityType: "WRONG"})
		return err
	}, pulumi.WithMocks("proj", "stack", &mocks{}))
	assert.ErrorContains(t, err, "SPOT|ON_DEMAND")
}

func TestPostgres_EncryptedPrivateManagedPassword(t *testing.T) {
	m := &mocks{}
	err := pulumi.RunErr(func(ctx *pulumi.Context) error {
		_, err := components.NewPostgresInstance(ctx, "db", &components.PostgresArgs{
			VpcID: pulumi.String("v"), KmsKeyArn: pulumi.String("arn:k"), SubnetIDs: pulumi.ToStringArray([]string{"a", "b"}),
			AllowFromSgIDs: []pulumi.StringInput{pulumi.String("sg-1")}, InstanceClass: "db.t4g.micro",
		})
		return err
	}, pulumi.WithMocks("proj", "stack", m))
	assert.NoError(t, err)
	db := m.res["aws:rds/instance:Instance"]
	if assert.Len(t, db, 1) {
		assert.Equal(t, true, db[0]["storageEncrypted"].V)
		assert.Equal(t, false, db[0]["publiclyAccessible"].V)
		assert.Equal(t, true, db[0]["manageMasterUserPassword"].V, "пароль лише в Secrets Manager, не в state")
		assert.Nil(t, db[0]["password"].V)
	}
}

func TestSubnetCIDR(t *testing.T) {
	for n, want := range map[int]string{1: "10.40.1.0/24", 101: "10.40.101.0/24", 255: "10.40.255.0/24"} {
		got, err := components.SubnetCIDR("10.40.0.0/16", 8, n)
		assert.NoError(t, err)
		assert.Equal(t, want, got, fmt.Sprint(n))
	}
	_, err := components.SubnetCIDR("10.40.0.0/16", 8, 256)
	assert.Error(t, err)
}

func TestBaseValidation(t *testing.T) {
	assert.NoError(t, config.Base{Name: "prod-sim", Region: "eu-north-1", Env: "prod"}.Validate())
	assert.ErrorContains(t, config.Base{Name: "prod-sim", Region: "us-east-1", Env: "prod"}.Validate(), "SCP")
	assert.ErrorContains(t, config.Base{Name: "X", Region: "eu-north-1", Env: "prod"}.Validate(), "base.name")
	assert.ErrorContains(t, config.Base{Name: "prod-sim", Region: "eu-north-1", Env: "qa"}.Validate(), "dev|stage|prod")
}
