SHELL := /bin/bash
export AWS_REGION ?= eu-north-1
export AWS_DEFAULT_REGION := $(AWS_REGION)
export NAME ?= prod-sim

ACCOUNT := $(shell aws sts get-caller-identity --query Account --output text 2>/dev/null)
STATE_BUCKET := $(NAME)-tfstate-$(ACCOUNT)
export TF_VAR_state_bucket := $(STATE_BUCKET)
export TF_VAR_admin_cidr := $(shell curl -fsS https://checkip.amazonaws.com 2>/dev/null | tr -d '\n')/32

TF := terraform
INIT = $(TF) init -input=false -reconfigure -backend-config="bucket=$(STATE_BUCKET)" >/dev/null

.PHONY: help up up-infra down nuke status kubeconfig addons verify-clean bootstrap network data cluster

help:
	@echo "make up-infra     шари 1-2: bootstrap, мережа, дані, EKS, аддони"
	@echo "make up           усе (шари 1-2 + GitOps/OTel/дані, якщо ввімкнено)"
	@echo "make down         знести все, окрім state-бакета, і перевірити, що нічого не лишилось"
	@echo "make nuke         down + знести state-бакет і бюджет"
	@echo "make status       короткий стан кластера"

# ---- Шар 1: bootstrap, мережа, дані ----
bootstrap:
	cd infra/00-bootstrap && $(TF) init -input=false >/dev/null && $(TF) apply -input=false -auto-approve

network:
	cd infra/10-network && $(INIT) && $(TF) apply -input=false -auto-approve

data:
	cd infra/20-data && $(INIT) && $(TF) apply -input=false -auto-approve

# ---- Шар 2: кластер і аддони ----
cluster:
	cd infra/30-cluster && $(INIT) && $(TF) apply -input=false -auto-approve

kubeconfig:
	aws eks update-kubeconfig --region $(AWS_REGION) --name $(NAME) --alias $(NAME)

addons:
	./scripts/addons.sh

up-infra: bootstrap network data cluster kubeconfig addons

up: up-infra
	./scripts/gitops.sh

status:
	@kubectl get nodes -o wide
	@kubectl get pods -A --no-headers | awk '{print $$4}' | sort | uniq -c

# ---- Знесення ----
down:
	./scripts/teardown-k8s.sh
	-cd infra/40-patroni && $(INIT) && $(TF) destroy -input=false -auto-approve -var ssm_bucket=$(NAME)-airflow-$(ACCOUNT)
	-cd infra/30-cluster && $(INIT) && $(TF) destroy -input=false -auto-approve
	-cd infra/20-data && $(INIT) && $(TF) destroy -input=false -auto-approve
	-cd infra/10-network && $(INIT) && $(TF) destroy -input=false -auto-approve
	./scripts/verify-clean.sh

nuke: down
	cd infra/00-bootstrap && $(TF) init -input=false >/dev/null && $(TF) destroy -input=false -auto-approve
	./scripts/verify-clean.sh --final

verify-clean:
	./scripts/verify-clean.sh

# ---- Шар 6: Patroni + etcd + HAProxy на EC2 (db1, db2, mon1) ----
patroni-infra:
	cd infra/40-patroni && $(INIT) && $(TF) apply -input=false -auto-approve -var ssm_bucket=$(NAME)-airflow-$(ACCOUNT)

patroni: patroni-infra
	./scripts/gen-inventory.sh
	cd ansible && ansible-galaxy collection install -r requirements.yml >/dev/null && SSM_BUCKET=$(NAME)-airflow-$(ACCOUNT) ansible-playbook playbooks/site.yml

patroni-down:
	cd infra/40-patroni && $(INIT) && $(TF) destroy -input=false -auto-approve -var ssm_bucket=$(NAME)-airflow-$(ACCOUNT)
