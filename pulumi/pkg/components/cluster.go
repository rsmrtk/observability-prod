package components

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/ec2"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/eks"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/iam"
	"github.com/pulumi/pulumi-aws/sdk/v7/go/aws/kms"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

//go:embed policies/lbc.json
var LBCPolicy string

// PodRole: роль, яку под отримує через EKS Pod Identity (trust = pods.eks.amazonaws.com).
type PodRole struct {
	Namespace string
	Account   string // ServiceAccount
	Policy    pulumi.StringInput
	Addon     bool // true: асоціацію створює addon (ebs-csi), не ми
}

type ClusterArgs struct {
	Name            string
	K8sVersion      string
	SubnetIDs       pulumi.StringArrayInput
	AdminCidr       string
	NodeTypes       []string
	CapacityType    string // SPOT | ON_DEMAND
	Min, Des, Max   int
	PodRoles        map[string]PodRole
	LogRetentionDay int
}

// Cluster: EKS + керована група вузлів + addons + Pod Identity ролі. Секрети k8s шифруються окремим KMS.
type Cluster struct {
	pulumi.ResourceState
	Name       pulumi.StringOutput
	Endpoint   pulumi.StringOutput
	CA         pulumi.StringOutput
	SgID       pulumi.StringOutput
	PodRoleArn map[string]pulumi.StringOutput
}

func trustFor(ctx *pulumi.Context, svc string, extra ...string) (string, error) {
	actions := append([]string{"sts:AssumeRole"}, extra...)
	d, err := iam.GetPolicyDocument(ctx, &iam.GetPolicyDocumentArgs{Statements: []iam.GetPolicyDocumentStatement{{
		Actions: actions, Principals: []iam.GetPolicyDocumentStatementPrincipal{{Type: "Service", Identifiers: []string{svc}}},
	}}})
	if err != nil {
		return "", err
	}
	return d.Json, nil
}

func NewCluster(ctx *pulumi.Context, name string, args *ClusterArgs, opts ...pulumi.ResourceOption) (*Cluster, error) {
	if args.CapacityType != "SPOT" && args.CapacityType != "ON_DEMAND" {
		return nil, fmt.Errorf("cluster %s: capacityType SPOT|ON_DEMAND", name)
	}
	c := &Cluster{PodRoleArn: map[string]pulumi.StringOutput{}}
	if err := ctx.RegisterComponentResource("prodsim:platform:Cluster", name, c, opts...); err != nil {
		return nil, err
	}
	parent := pulumi.Parent(c)

	// Ключ шифрування секретів k8s (envelope encryption)
	secKey, err := kms.NewKey(ctx, name+"-secrets", &kms.KeyArgs{Description: pulumi.String(args.Name + " eks secrets"), EnableKeyRotation: pulumi.Bool(true), DeletionWindowInDays: pulumi.Int(7)}, parent)
	if err != nil {
		return nil, err
	}

	clusterTrust, err := trustFor(ctx, "eks.amazonaws.com", "sts:TagSession")
	if err != nil {
		return nil, err
	}
	clusterRole, err := iam.NewRole(ctx, name+"-cluster", &iam.RoleArgs{AssumeRolePolicy: pulumi.String(clusterTrust)}, parent)
	if err != nil {
		return nil, err
	}
	var clusterAtt []pulumi.Resource
	for i, pol := range []string{"AmazonEKSClusterPolicy"} {
		a, err := iam.NewRolePolicyAttachment(ctx, fmt.Sprintf("%s-cluster-%d", name, i), &iam.RolePolicyAttachmentArgs{Role: clusterRole.Name, PolicyArn: pulumi.String("arn:aws:iam::aws:policy/" + pol)}, parent)
		if err != nil {
			return nil, err
		}
		clusterAtt = append(clusterAtt, a)
	}
	// KMS для шифрування секретів: роль кластера має право користуватись ключем
	if _, err = iam.NewRolePolicy(ctx, name+"-cluster-kms", &iam.RolePolicyArgs{Role: clusterRole.ID(), Policy: secKey.Arn.ApplyT(func(a string) string {
		return `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["kms:Encrypt","kms:Decrypt","kms:ListGrants","kms:DescribeKey"],"Resource":"` + a + `"}]}`
	}).(pulumi.StringOutput)}, parent); err != nil {
		return nil, err
	}

	cluster, err := eks.NewCluster(ctx, name, &eks.ClusterArgs{
		Name: pulumi.String(args.Name), RoleArn: clusterRole.Arn, Version: pulumi.String(args.K8sVersion),
		VpcConfig: &eks.ClusterVpcConfigArgs{
			SubnetIds: args.SubnetIDs, EndpointPrivateAccess: pulumi.Bool(true), EndpointPublicAccess: pulumi.Bool(true),
			PublicAccessCidrs: pulumi.StringArray{pulumi.String(args.AdminCidr)},
		},
		AccessConfig: &eks.ClusterAccessConfigArgs{AuthenticationMode: pulumi.String("API"), BootstrapClusterCreatorAdminPermissions: pulumi.Bool(true)},
		EncryptionConfig: &eks.ClusterEncryptionConfigArgs{
			Provider: &eks.ClusterEncryptionConfigProviderArgs{KeyArn: secKey.Arn}, Resources: pulumi.StringArray{pulumi.String("secrets")},
		},
		EnabledClusterLogTypes: pulumi.StringArray{pulumi.String("audit"), pulumi.String("authenticator")},
	}, parent, pulumi.DependsOn(clusterAtt))
	if err != nil {
		return nil, err
	}

	nodeTrust, err := trustFor(ctx, "ec2.amazonaws.com")
	if err != nil {
		return nil, err
	}
	nodeRole, err := iam.NewRole(ctx, name+"-node", &iam.RoleArgs{AssumeRolePolicy: pulumi.String(nodeTrust)}, parent)
	if err != nil {
		return nil, err
	}
	for i, pol := range []string{"AmazonEKSWorkerNodePolicy", "AmazonEKS_CNI_Policy", "AmazonEC2ContainerRegistryReadOnly", "AmazonSSMManagedInstanceCore"} {
		if _, err = iam.NewRolePolicyAttachment(ctx, fmt.Sprintf("%s-node-%d", name, i), &iam.RolePolicyAttachmentArgs{Role: nodeRole.Name, PolicyArn: pulumi.String("arn:aws:iam::aws:policy/" + pol)}, parent); err != nil {
			return nil, err
		}
	}

	// Pod Identity ролі
	var assocDeps []pulumi.Resource
	for key, pr := range args.PodRoles {
		podTrust, err := trustFor(ctx, "pods.eks.amazonaws.com", "sts:TagSession")
		if err != nil {
			return nil, err
		}
		r, err := iam.NewRole(ctx, name+"-pod-"+key, &iam.RoleArgs{AssumeRolePolicy: pulumi.String(podTrust)}, parent)
		if err != nil {
			return nil, err
		}
		if _, err = iam.NewRolePolicy(ctx, name+"-pod-"+key, &iam.RolePolicyArgs{Role: r.ID(), Policy: pr.Policy}, parent); err != nil {
			return nil, err
		}
		c.PodRoleArn[key] = r.Arn
		if !pr.Addon {
			a, err := eks.NewPodIdentityAssociation(ctx, name+"-pod-"+key, &eks.PodIdentityAssociationArgs{
				ClusterName: cluster.Name, Namespace: pulumi.String(pr.Namespace), ServiceAccount: pulumi.String(pr.Account), RoleArn: r.Arn,
			}, parent)
			if err != nil {
				return nil, err
			}
			assocDeps = append(assocDeps, a)
		}
	}

	// Addons, що потрібні ДО вузлів (мережа і Pod Identity agent)
	vpcCni, err := eks.NewAddon(ctx, name+"-vpc-cni", &eks.AddonArgs{
		ClusterName: cluster.Name, AddonName: pulumi.String("vpc-cni"), ResolveConflictsOnCreate: pulumi.String("OVERWRITE"),
		ConfigurationValues: pulumi.String(`{"enableNetworkPolicy":"true"}`),
	}, parent)
	if err != nil {
		return nil, err
	}
	podAgent, err := eks.NewAddon(ctx, name+"-pod-identity-agent", &eks.AddonArgs{ClusterName: cluster.Name, AddonName: pulumi.String("eks-pod-identity-agent")}, parent)
	if err != nil {
		return nil, err
	}

	// Launch template: IMDSv2 hop limit 1 (поди не дістануть креденшіали вузла) і шифрований диск
	lt, err := ec2.NewLaunchTemplate(ctx, name+"-nodes", &ec2.LaunchTemplateArgs{
		MetadataOptions: &ec2.LaunchTemplateMetadataOptionsArgs{HttpEndpoint: pulumi.String("enabled"), HttpTokens: pulumi.String("required"), HttpPutResponseHopLimit: pulumi.Int(1)},
		BlockDeviceMappings: ec2.LaunchTemplateBlockDeviceMappingArray{&ec2.LaunchTemplateBlockDeviceMappingArgs{
			DeviceName: pulumi.String("/dev/xvda"), Ebs: &ec2.LaunchTemplateBlockDeviceMappingEbsArgs{VolumeSize: pulumi.Int(40), VolumeType: pulumi.String("gp3"), Encrypted: pulumi.String("true")},
		}},
	}, parent)
	if err != nil {
		return nil, err
	}
	ng, err := eks.NewNodeGroup(ctx, name+"-main", &eks.NodeGroupArgs{
		ClusterName: cluster.Name, NodeRoleArn: nodeRole.Arn, SubnetIds: args.SubnetIDs, AmiType: pulumi.String("AL2023_x86_64_STANDARD"),
		InstanceTypes: pulumi.ToStringArray(args.NodeTypes), CapacityType: pulumi.String(args.CapacityType),
		ScalingConfig:  &eks.NodeGroupScalingConfigArgs{MinSize: pulumi.Int(args.Min), DesiredSize: pulumi.Int(args.Des), MaxSize: pulumi.Int(args.Max)},
		LaunchTemplate: &eks.NodeGroupLaunchTemplateArgs{Id: lt.ID(), Version: lt.LatestVersion.ApplyT(func(v int) string { return fmt.Sprint(v) }).(pulumi.StringOutput)},
		// cluster-autoscaler сам міняє desired: Pulumi не має його відкочувати
		Tags: pulumi.StringMap{"k8s.io/cluster-autoscaler/enabled": pulumi.String("true"), "k8s.io/cluster-autoscaler/" + args.Name: pulumi.String("owned")},
	}, parent, pulumi.DependsOn([]pulumi.Resource{vpcCni, podAgent}), pulumi.IgnoreChanges([]string{"scalingConfig.desiredSize"}))
	if err != nil {
		return nil, err
	}

	// Addons після вузлів
	for _, a := range []string{"coredns", "kube-proxy", "metrics-server"} {
		if _, err = eks.NewAddon(ctx, name+"-"+a, &eks.AddonArgs{ClusterName: cluster.Name, AddonName: pulumi.String(a)}, parent, pulumi.DependsOn([]pulumi.Resource{ng})); err != nil {
			return nil, err
		}
	}
	if ebs, ok := c.PodRoleArn["ebs-csi"]; ok {
		if _, err = eks.NewAddon(ctx, name+"-ebs-csi", &eks.AddonArgs{
			ClusterName: cluster.Name, AddonName: pulumi.String("aws-ebs-csi-driver"),
			PodIdentityAssociations: eks.AddonPodIdentityAssociationArray{&eks.AddonPodIdentityAssociationArgs{RoleArn: ebs, ServiceAccount: pulumi.String("ebs-csi-controller-sa")}},
		}, parent, pulumi.DependsOn([]pulumi.Resource{ng})); err != nil {
			return nil, err
		}
	}
	_ = assocDeps

	c.Name, c.Endpoint = cluster.Name, cluster.Endpoint
	c.CA = cluster.CertificateAuthority.Data().Elem()
	c.SgID = cluster.VpcConfig.ClusterSecurityGroupId().Elem()
	return c, ctx.RegisterResourceOutputs(c, pulumi.Map{"name": c.Name, "endpoint": c.Endpoint})
}

// KubeconfigJSON: kubeconfig з exec-плагіном `aws eks get-token`, без довгоживучих токенів.
func KubeconfigJSON(name, endpoint, ca, region string) string {
	cfg := map[string]interface{}{
		"apiVersion": "v1", "kind": "Config", "current-context": name,
		"clusters": []interface{}{map[string]interface{}{"name": name, "cluster": map[string]interface{}{"server": endpoint, "certificate-authority-data": ca}}},
		"contexts": []interface{}{map[string]interface{}{"name": name, "context": map[string]interface{}{"cluster": name, "user": name}}},
		"users": []interface{}{map[string]interface{}{"name": name, "user": map[string]interface{}{"exec": map[string]interface{}{
			"apiVersion": "client.authentication.k8s.io/v1beta1", "command": "aws", "args": []string{"eks", "get-token", "--cluster-name", name, "--region", region},
		}}}},
	}
	b, _ := json.Marshal(cfg)
	return string(b)
}
