package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes"
	corev1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/core/v1"
	helmv3 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/helm/v3"
	metav1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/meta/v1"
	netv1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/networking/v1"
	storagev1 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/storage/v1"
	yamlv2 "github.com/pulumi/pulumi-kubernetes/sdk/v4/go/kubernetes/yaml/v2"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"gopkg.in/yaml.v3"

	"prodsim/pkg/components"
	"prodsim/pkg/config"
	"prodsim/pkg/refs"
)

type appsConfig struct {
	RepoRoot string `json:"repoRoot"` // корінь репо відносно проєкту
}

func (c appsConfig) Validate() error {
	if c.RepoRoot == "" {
		return fmt.Errorf("repoRoot обов'язковий")
	}
	return nil
}

// Версії чартів зафіксовані (перевірено helm show chart 2026-12-01).
type chart struct{ name, repo, chart, version, ns string }

var charts = []chart{
	{"aws-load-balancer-controller", "https://aws.github.io/eks-charts", "aws-load-balancer-controller", "3.7.0", "kube-system"},
	{"cluster-autoscaler", "https://kubernetes.github.io/autoscaler", "cluster-autoscaler", "9.61.0", "kube-system"},
	{"external-secrets", "https://charts.external-secrets.io", "external-secrets", "2.15.0", "external-secrets"},
	{"argo-rollouts", "https://argoproj.github.io/argo-helm", "argo-rollouts", "2.43.12", "argo-rollouts"},
	{"argocd", "https://argoproj.github.io/argo-helm", "argo-cd", "10.20.2", "argocd"},
	{"kps", "https://prometheus-community.github.io/helm-charts", "kube-prometheus-stack", "94.3.0", "observability"},
	{"tempo", "https://grafana.github.io/helm-charts", "tempo", "1.24.4", "observability"},
	{"loki", "https://grafana.github.io/helm-charts", "loki", "7.7.0", "observability"},
	{"otel-operator", "https://open-telemetry.github.io/opentelemetry-helm-charts", "opentelemetry-operator", "0.130.0", "observability"},
}

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		base, err := config.LoadBase(ctx)
		if err != nil {
			return err
		}
		ac, err := config.Load(ctx, "apps", appsConfig{RepoRoot: "../../.."})
		if err != nil {
			return err
		}
		cl, err := refs.NewCluster(ctx, base.Org, ctx.Stack())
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

		kc := pulumi.All(cl.Name, cl.Endpoint, cl.CertAuthority).ApplyT(func(v []interface{}) string {
			return components.KubeconfigJSON(v[0].(string), v[1].(string), v[2].(string), base.Region)
		}).(pulumi.StringOutput)
		k8s, err := kubernetes.NewProvider(ctx, "k8s", &kubernetes.ProviderArgs{Kubeconfig: kc})
		if err != nil {
			return err
		}
		p := pulumi.Provider(k8s)

		// Namespaces з Pod Security Standards
		psa := func(enforce string) pulumi.StringMap {
			return pulumi.StringMap{"pod-security.kubernetes.io/enforce": pulumi.String(enforce), "pod-security.kubernetes.io/warn": pulumi.String("restricted")}
		}
		nsNames := map[string]string{"demo-dev": "restricted", "demo-stage": "restricted", "demo-prod": "restricted", "observability": "privileged", "argocd": "baseline", "airflow": "baseline", "mlflow": "baseline", "argo-rollouts": "baseline", "external-secrets": "baseline"}
		nss := map[string]*corev1.Namespace{}
		for n, lvl := range nsNames {
			ns, err := corev1.NewNamespace(ctx, n, &corev1.NamespaceArgs{Metadata: &metav1.ObjectMetaArgs{Name: pulumi.String(n), Labels: psa(lvl)}}, p)
			if err != nil {
				return err
			}
			nss[n] = ns
		}

		// gp3 за замовчуванням
		if _, err = storagev1.NewStorageClass(ctx, "gp3", &storagev1.StorageClassArgs{
			Metadata:    &metav1.ObjectMetaArgs{Name: pulumi.String("gp3"), Annotations: pulumi.StringMap{"storageclass.kubernetes.io/is-default-class": pulumi.String("true")}},
			Provisioner: pulumi.String("ebs.csi.aws.com"), Parameters: pulumi.StringMap{"type": pulumi.String("gp3"), "encrypted": pulumi.String("true")},
			VolumeBindingMode: pulumi.String("WaitForFirstConsumer"), AllowVolumeExpansion: pulumi.Bool(true),
		}, p); err != nil {
			return err
		}

		// Default deny + DNS egress для demo-*
		for _, n := range []string{"demo-dev", "demo-stage", "demo-prod"} {
			if _, err = netv1.NewNetworkPolicy(ctx, "deny-"+n, &netv1.NetworkPolicyArgs{
				Metadata: &metav1.ObjectMetaArgs{Name: pulumi.String("default-deny-all"), Namespace: pulumi.String(n)},
				Spec:     &netv1.NetworkPolicySpecArgs{PodSelector: &metav1.LabelSelectorArgs{}, PolicyTypes: pulumi.StringArray{pulumi.String("Ingress"), pulumi.String("Egress")}},
			}, p, pulumi.DependsOn([]pulumi.Resource{nss[n]})); err != nil {
				return err
			}
			if _, err = netv1.NewNetworkPolicy(ctx, "dns-"+n, &netv1.NetworkPolicyArgs{
				Metadata: &metav1.ObjectMetaArgs{Name: pulumi.String("allow-dns-egress"), Namespace: pulumi.String(n)},
				Spec: &netv1.NetworkPolicySpecArgs{
					PodSelector: &metav1.LabelSelectorArgs{}, PolicyTypes: pulumi.StringArray{pulumi.String("Egress")},
					Egress: netv1.NetworkPolicyEgressRuleArray{&netv1.NetworkPolicyEgressRuleArgs{
						To:    netv1.NetworkPolicyPeerArray{&netv1.NetworkPolicyPeerArgs{NamespaceSelector: &metav1.LabelSelectorArgs{MatchLabels: pulumi.StringMap{"kubernetes.io/metadata.name": pulumi.String("kube-system")}}}},
						Ports: netv1.NetworkPolicyPortArray{&netv1.NetworkPolicyPortArgs{Protocol: pulumi.String("UDP"), Port: pulumi.Int(53)}, &netv1.NetworkPolicyPortArgs{Protocol: pulumi.String("TCP"), Port: pulumi.Int(53)}},
					}},
				},
			}, p, pulumi.DependsOn([]pulumi.Resource{nss[n]})); err != nil {
				return err
			}
		}

		// Helm-релізи
		root := ac.RepoRoot
		extra := map[string]pulumi.Map{
			"aws-load-balancer-controller": {"clusterName": cl.Name, "region": pulumi.String(base.Region), "vpcId": net.VpcID,
				"serviceAccount": pulumi.Map{"create": pulumi.Bool(true), "name": pulumi.String("aws-load-balancer-controller")}},
			"cluster-autoscaler": {"autoDiscovery": pulumi.Map{"clusterName": cl.Name}, "awsRegion": pulumi.String(base.Region)},
			"external-secrets":   {"installCRDs": pulumi.Bool(true), "serviceAccount": pulumi.Map{"name": pulumi.String("external-secrets")}},
			"argocd": {"dex": pulumi.Map{"enabled": pulumi.Bool(false)}, "notifications": pulumi.Map{"enabled": pulumi.Bool(false)},
				"configs": pulumi.Map{"params": pulumi.Map{"server.insecure": pulumi.Bool(true)}}},
			"argo-rollouts": {"dashboard": pulumi.Map{"enabled": pulumi.Bool(false)}},
		}
		valuesFile := map[string]string{
			"cluster-autoscaler": "k8s/values/cluster-autoscaler.yaml", "kps": "k8s/values/observability/kube-prometheus-stack.yaml",
			"tempo": "k8s/values/observability/tempo.yaml", "loki": "k8s/values/observability/loki.yaml", "otel-operator": "k8s/values/observability/otel-operator.yaml",
		}
		rel := map[string]*helmv3.Release{}
		for _, c := range charts {
			vals := pulumi.Map{}
			if f, ok := valuesFile[c.name]; ok {
				raw, err := os.ReadFile(filepath.Join(root, f))
				if err != nil {
					return err
				}
				var m map[string]interface{}
				if err := yaml.Unmarshal(raw, &m); err != nil {
					return fmt.Errorf("%s: %w", f, err)
				}
				for k, v := range m {
					vals[k] = toInput(v)
				}
			}
			for k, v := range extra[c.name] {
				vals[k] = v
			}
			if c.name == "tempo" || c.name == "loki" {
				// бакет телеметрії підставляється з outputs шару даних
				vals = substituteBucket(vals, data.BucketNames["telemetry"])
			}
			deps := nsDeps(c.ns, nss)
			if lbc, ok := rel["aws-load-balancer-controller"]; ok && c.name != "aws-load-balancer-controller" {
				deps = append(deps, lbc)
			}
			r, err := helmv3.NewRelease(ctx, c.name, &helmv3.ReleaseArgs{
				Name: pulumi.String(c.name), Chart: pulumi.String(c.chart), Version: pulumi.String(c.version), Namespace: pulumi.String(c.ns),
				CreateNamespace: pulumi.Bool(false), RepositoryOpts: &helmv3.RepositoryOptsArgs{Repo: pulumi.String(c.repo)},
				Values: vals, Timeout: pulumi.Int(900), SkipAwait: pulumi.Bool(false),
			}, p, pulumi.DependsOn(deps))
			if err != nil {
				return err
			}
			rel[c.name] = r
		}

		// CR-и, що потребують CRD з релізів вище
		crs := []struct {
			name, file string
			after      []string
		}{
			{"otel-rbac", "k8s/manifests/observability/otel-rbac.yaml", []string{"otel-operator"}},
			{"otel-collectors", "otel", []string{"otel-operator", "kps", "tempo", "loki"}},
			{"slo-rules", "k8s/manifests/observability/slo-rules.yaml", []string{"kps"}},
			{"otel-podmonitor", "k8s/manifests/observability/otel-podmonitor.yaml", []string{"kps", "otel-operator"}},
			{"secret-store", "k8s/base/clustersecretstore.yaml", []string{"external-secrets"}},
			{"loadgen", "k8s/manifests/observability/loadgen.yaml", []string{"kps"}},
		}
		crRes := map[string][]pulumi.Resource{}
		for _, cr := range crs {
			var deps []pulumi.Resource
			for _, a := range cr.after {
				deps = append(deps, rel[a])
			}
			files := []string{filepath.Join(root, cr.file)}
			if cr.file == "otel" {
				files = []string{filepath.Join(root, "otel/gateway.yaml"), filepath.Join(root, "otel/agent.yaml"), filepath.Join(root, "otel/instrumentation.yaml")}
			}
			for i, f := range files {
				raw, err := os.ReadFile(f)
				if err != nil {
					return err
				}
				text := strings.ReplaceAll(string(raw), "__REGION__", base.Region)
				g, gerr := yamlv2.NewConfigGroup(ctx, fmt.Sprintf("%s-%d", cr.name, i), &yamlv2.ConfigGroupArgs{Yaml: pulumi.String(text)}, p, pulumi.DependsOn(deps))
				if gerr != nil {
					return gerr
				}
				crRes[cr.name] = append(crRes[cr.name], g)
			}
		}

		// ---- Дашборди як код: k8s/dashboards/<Папка>/<uid>.json → ConfigMap із міткою grafana_dashboard ----
		dashFiles, derr := filepath.Glob(filepath.Join(root, "k8s/dashboards/*/*.json"))
		if derr != nil {
			return derr
		}
		for _, f := range dashFiles {
			body, rerr := os.ReadFile(f)
			if rerr != nil {
				return rerr
			}
			folder := filepath.Base(filepath.Dir(f))
			uid := strings.TrimSuffix(filepath.Base(f), ".json")
			if _, err = corev1.NewConfigMap(ctx, "dash-"+uid, &corev1.ConfigMapArgs{
				Metadata: &metav1.ObjectMetaArgs{
					Name: pulumi.String("dash-" + uid), Namespace: pulumi.String("observability"),
					Labels:      pulumi.StringMap{"grafana_dashboard": pulumi.String("1")},
					Annotations: pulumi.StringMap{"grafana_folder": pulumi.String(folder)},
				},
				Data: pulumi.StringMap{uid + ".json": pulumi.String(string(body))},
			}, p, pulumi.DependsOn([]pulumi.Resource{rel["kps"]})); err != nil {
				return err
			}
		}

		// ---- Навантаження: MLflow, Airflow, demo-api (залежать від RDS, ECR, S3 з шару даних) ----
		secretName := data.RdsSecretArn.ApplyT(func(a string) string {
			i := strings.Index(a, "secret:")
			if i < 0 || len(a) < i+14 {
				return a
			}
			n := a[i+7:]
			return n[:len(n)-7] // відкинути суфікс -XXXXXX
		}).(pulumi.StringOutput)

		esoDeps := []pulumi.Resource{rel["external-secrets"]}
		tmpl := func(file string) pulumi.StringOutput {
			raw, rerr := os.ReadFile(filepath.Join(root, file))
			if rerr != nil {
				panic(rerr)
			}
			return pulumi.All(data.RdsEndpoint, secretName, data.EcrMlflowURL, data.BucketNames["mlflow"]).ApplyT(func(v []interface{}) string {
				t := string(raw)
				t = strings.ReplaceAll(t, "__RDS_ENDPOINT__", v[0].(string))
				t = strings.ReplaceAll(t, "__RDS_SECRET_NAME__", v[1].(string))
				t = strings.ReplaceAll(t, "__ECR_MLFLOW__", v[2].(string))
				t = strings.ReplaceAll(t, "__MLFLOW_BUCKET__", v[3].(string))
				return t
			}).(pulumi.StringOutput)
		}

		mlflow, err := yamlv2.NewConfigGroup(ctx, "mlflow", &yamlv2.ConfigGroupArgs{Yaml: tmpl("k8s/templates/mlflow.yaml")},
			p, pulumi.DependsOn(append(esoDeps, nss["mlflow"])))
		if err != nil {
			return err
		}
		_ = mlflow

		airSecrets, err := yamlv2.NewConfigGroup(ctx, "airflow-secrets", &yamlv2.ConfigGroupArgs{Yaml: tmpl("k8s/templates/airflow-secrets.yaml")},
			p, pulumi.DependsOn(append(esoDeps, nss["airflow"])))
		if err != nil {
			return err
		}
		dag, err := os.ReadFile(filepath.Join(root, "k8s/dags/hello_prod_sim.py"))
		if err != nil {
			return err
		}
		dagCM, err := corev1.NewConfigMap(ctx, "airflow-dags", &corev1.ConfigMapArgs{
			Metadata: &metav1.ObjectMetaArgs{Name: pulumi.String("airflow-dags"), Namespace: pulumi.String("airflow")},
			Data:     pulumi.StringMap{"hello_prod_sim.py": pulumi.String(string(dag))},
		}, p, pulumi.DependsOn([]pulumi.Resource{nss["airflow"]}))
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(filepath.Join(root, "k8s/values/data/airflow.yaml"))
		if err != nil {
			return err
		}
		var av map[string]interface{}
		if err := yaml.Unmarshal(raw, &av); err != nil {
			return err
		}
		avals := pulumi.Map{}
		for k, v := range av {
			avals[k] = toInput(v)
		}
		if _, err = helmv3.NewRelease(ctx, "airflow", &helmv3.ReleaseArgs{
			Name: pulumi.String("airflow"), Chart: pulumi.String("airflow"), Version: pulumi.String("1.22.0"), Namespace: pulumi.String("airflow"),
			RepositoryOpts: &helmv3.RepositoryOptsArgs{Repo: pulumi.String("https://airflow.apache.org")}, Values: avals, Timeout: pulumi.Int(900),
		}, p, pulumi.DependsOn([]pulumi.Resource{airSecrets, dagCM})); err != nil {
			return err
		}

		// demo-api в трьох середовищах з паритетом: один чарт, різниться лише env/replicas
		for env, replicas := range map[string]int{"dev": 1, "stage": 2, "prod": 2} {
			errRate := map[string]string{"dev": "0", "stage": "0.008", "prod": "0"}[env]
			vals := pulumi.Map{
				"env": pulumi.String(env), "replicas": pulumi.Int(replicas), "errorRate": pulumi.String(errRate),
				"image": pulumi.Map{"repository": data.EcrDemoURL, "tag": pulumi.String("v1")},
				"db":    pulumi.Map{"host": data.RdsEndpoint, "secretKey": secretName},
			}
			if _, err = helmv3.NewRelease(ctx, "demo-api-"+env, &helmv3.ReleaseArgs{
				Name: pulumi.String("demo-api"), Chart: pulumi.String(filepath.Join(root, "k8s/charts/demo-api")), Namespace: pulumi.String("demo-" + env),
				Values: vals, Timeout: pulumi.Int(600),
			}, p, pulumi.DependsOn(append([]pulumi.Resource{rel["argo-rollouts"], rel["external-secrets"], nss["demo-"+env]}, crRes["otel-collectors"]...))); err != nil {
				return err
			}
		}

		ctx.Export("namespaces", pulumi.ToStringArray(keys(nsNames)))
		return nil
	})
}

func nsDeps(ns string, nss map[string]*corev1.Namespace) []pulumi.Resource {
	if n, ok := nss[ns]; ok {
		return []pulumi.Resource{n}
	}
	return nil
}

func keys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// toInput перетворює розібраний YAML у pulumi.Input (рекурсивно).
func toInput(v interface{}) pulumi.Input {
	switch t := v.(type) {
	case map[string]interface{}:
		m := pulumi.Map{}
		for k, x := range t {
			m[k] = toInput(x)
		}
		return m
	case []interface{}:
		var a pulumi.Array
		for _, x := range t {
			a = append(a, toInput(x))
		}
		return a
	case string:
		return pulumi.String(t)
	case bool:
		return pulumi.Bool(t)
	case int:
		return pulumi.Int(t)
	case float64:
		return pulumi.Float64(t)
	case nil:
		return pulumi.String("")
	default:
		return pulumi.Sprintf("%v", t)
	}
}

// substituteBucket замінює __TELEMETRY_BUCKET__ у значеннях (рекурсивно) на Output імені бакета.
func substituteBucket(m pulumi.Map, bucket pulumi.StringOutput) pulumi.Map {
	out := pulumi.Map{}
	for k, v := range m {
		out[k] = subst(v, bucket)
	}
	return out
}

func subst(v pulumi.Input, bucket pulumi.StringOutput) pulumi.Input {
	switch t := v.(type) {
	case pulumi.Map:
		return substituteBucket(t, bucket)
	case pulumi.Array:
		var a pulumi.Array
		for _, x := range t {
			a = append(a, subst(x, bucket))
		}
		return a
	case pulumi.String:
		if strings.Contains(string(t), "__TELEMETRY_BUCKET__") {
			return bucket.ApplyT(func(b string) string { return strings.ReplaceAll(string(t), "__TELEMETRY_BUCKET__", b) }).(pulumi.StringOutput)
		}
		return t
	default:
		return v
	}
}
