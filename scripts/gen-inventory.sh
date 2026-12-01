#!/usr/bin/env bash
# Інвентар Ansible з Terraform output: ansible_host = id інстанса (SSM), lab_ip = приватна адреса
set -euo pipefail
cd "$(dirname "$0")/.."
TF=$(cd infra/40-patroni && terraform output -json nodes)
python3 - "$TF" > ansible/inventory/hosts.yml <<'PY'
import json, sys
nodes = json.loads(sys.argv[1])
groups = {}
for name, n in nodes.items():
    groups.setdefault(n["group"], {})[name] = {"ansible_host": n["id"], "lab_ip": n["ip"]}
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
