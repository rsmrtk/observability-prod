#!/usr/bin/env bash
# Інвентар Ansible з Terraform output: ansible_host = id інстанса (SSM), lab_ip = приватна адреса
set -euo pipefail
cd "$(dirname "$0")/.."
TF=$(cd pulumi/projects/40-patroni && PULUMI_BACKEND_URL="s3://${NAME:-prod-sim}-pulumi-state-$(aws sts get-caller-identity --query Account --output text)?region=eu-north-1&awssdk=v2" pulumi stack output nodes --json --stack prod)
python3 - "$TF" > ansible/inventory/hosts.yml <<'PY'
import json, sys
nodes = json.loads(sys.argv[1])
groups = {}
for name, n in nodes.items():
    groups.setdefault("monitoring" if name.startswith("mon") else "db", {})[name] = {"ansible_host": n["id"], "lab_ip": n["ip"]}
out = ["all:", "  children:"]
for g, hosts in groups.items():
    out.append(f"    {g}:")
    out.append("      hosts:")
    for h, v in hosts.items():
        out.append(f"        {h}:")
        for k, val in v.items():
            out.append(f"          {k}: {val}")
print("\n".join(out))
PY
echo "ansible/inventory/hosts.yml згенеровано"
