// Той самий шар, що infra/ml-ns-tf: namespace, ResourceQuota, LimitRange, default-deny NetworkPolicy.
package main

import (
	corev1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/core/v1"
	metav1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/meta/v1"
	netv1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/networking/v1"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		cfg := config.New(ctx, "")
		name := cfg.Get("name")
		if name == "" {
			name = "ml-pulumi"
		}

		ns, err := corev1.NewNamespace(ctx, "ns", &corev1.NamespaceArgs{
			Metadata: &metav1.ObjectMetaArgs{
				Name: pulumi.String(name),
				Labels: pulumi.StringMap{
					"pod-security.kubernetes.io/enforce": pulumi.String("baseline"),
					"pod-security.kubernetes.io/warn":    pulumi.String("restricted"),
					"managed-by":                         pulumi.String("pulumi"),
				},
			},
		})
		if err != nil {
			return err
		}

		if _, err = corev1.NewResourceQuota(ctx, "quota", &corev1.ResourceQuotaArgs{
			Metadata: &metav1.ObjectMetaArgs{Name: pulumi.String("ml-quota"), Namespace: ns.Metadata.Name()},
			Spec: &corev1.ResourceQuotaSpecArgs{
				Hard: pulumi.StringMap{
					"requests.cpu":    pulumi.String("4"),
					"requests.memory": pulumi.String("8Gi"),
					"pods":            pulumi.String("30"),
				},
			},
		}); err != nil {
			return err
		}

		if _, err = corev1.NewLimitRange(ctx, "limits", &corev1.LimitRangeArgs{
			Metadata: &metav1.ObjectMetaArgs{Name: pulumi.String("ml-defaults"), Namespace: ns.Metadata.Name()},
			Spec: &corev1.LimitRangeSpecArgs{
				Limits: corev1.LimitRangeItemArray{
					&corev1.LimitRangeItemArgs{
						Type:           pulumi.String("Container"),
						Default:        pulumi.StringMap{"memory": pulumi.String("512Mi")},
						DefaultRequest: pulumi.StringMap{"cpu": pulumi.String("50m"), "memory": pulumi.String("128Mi")},
					},
				},
			},
		}); err != nil {
			return err
		}

		if _, err = netv1.NewNetworkPolicy(ctx, "deny", &netv1.NetworkPolicyArgs{
			Metadata: &metav1.ObjectMetaArgs{Name: pulumi.String("default-deny-ingress"), Namespace: ns.Metadata.Name()},
			Spec: &netv1.NetworkPolicySpecArgs{
				PodSelector: &metav1.LabelSelectorArgs{},
				PolicyTypes: pulumi.StringArray{pulumi.String("Ingress")},
			},
		}); err != nil {
			return err
		}

		ctx.Export("namespace", ns.Metadata.Name())
		return nil
	})
}
