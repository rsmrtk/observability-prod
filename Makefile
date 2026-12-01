SHELL := /bin/bash
export AWS_REGION ?= eu-north-1
export AWS_DEFAULT_REGION := $(AWS_REGION)
export NAME ?= prod-sim

ACCOUNT := $(shell aws sts get-caller-identity --query Account --output text 2>/dev/null)
TF_STATE_BUCKET := $(NAME)-tfstate-$(ACCOUNT)
export TF_VAR_admin_cidr := $(shell curl -fsS https://checkip.amazonaws.com 2>/dev/null | tr -d '\n')/32

TF := terraform
LIVE := infra/live/prod/eu-north-1
TF_INIT = $(TF) init -input=false -reconfigure -backend-config=backend.hcl -backend-config="bucket=$(TF_STATE_BUCKET)" >/dev/null

.PHONY: help up down nuke status verify-clean test pulumi-bootstrap pulumi-preview patroni \
        tf-bootstrap tf-up tf-down tf-nuke tf-test tf-lint

help:
	@echo "Основний шлях: Pulumi (Go), шари в pulumi/projects. Terraform: двійник (make tf-*)"
	@echo "make pulumi-bootstrap  один раз: бакет стану, KMS, бюджет (стан мігрує в S3)"
	@echo "make up                усі шари Pulumi: мережа, дані, EKS, Patroni EC2, аддони"
	@echo "make patroni           налаштувати Patroni через Ansible (після make up)"
	@echo "make down              знести все (зворотний порядок) і перевірити, що нічого не лишилось"
	@echo "make nuke              down + знести стан і бюджет"
	@echo "make test              go vet + unit-тести компонентів (mocks)"
	@echo "make pulumi-preview    preview шарів без залежностей"
	@echo "make status            короткий стан кластера"

# ================= Pulumi (основний) =================
pulumi-bootstrap:
	./scripts/pulumi.sh bootstrap

up:
	./scripts/pulumi.sh up

pulumi-preview:
	./scripts/pulumi.sh preview

test:
	cd pulumi && go vet ./... && go test -count=1 ./tests/...

# Ansible через SSM: інвентар з outputs стеку 40-patroni
patroni:
	./scripts/gen-inventory.sh
	cd ansible && ansible-galaxy collection install -r requirements.yml >/dev/null && \
	  OBJC_DISABLE_INITIALIZE_FORK_SAFETY=YES SSM_BUCKET=$$(cd ../pulumi/projects/20-data && PULUMI_BACKEND_URL="s3://$(NAME)-pulumi-state-$(ACCOUNT)?region=$(AWS_REGION)&awssdk=v2" pulumi stack output bucketName-airflow --stack prod) \
	  ansible-playbook playbooks/site.yml

status:
	@kubectl get nodes -o wide
	@kubectl get pods -A --no-headers | awk '{print $$4}' | sort | uniq -c

down:
	./scripts/pulumi.sh down
	./scripts/verify-clean.sh

nuke: down
	./scripts/pulumi.sh down 00-bootstrap
	./scripts/verify-clean.sh --final

verify-clean:
	./scripts/verify-clean.sh

# ================= Terraform (двійник; НЕ застосовувати одночасно з Pulumi) =================
# Порядок шарів: bootstrap, network, data, cluster, patroni (кожен зі своїм state)
tf-bootstrap:
	cd infra/bootstrap && $(TF) init -input=false >/dev/null && $(TF) apply -input=false -auto-approve

tf-up: tf-bootstrap
	@for l in network data cluster; do \
	  echo ">> $$l"; (cd $(LIVE)/$$l && $(TF_INIT) && $(TF) apply -input=false -auto-approve) || exit 1; \
	done

tf-down:
	./scripts/teardown-k8s.sh
	-cd $(LIVE)/patroni && $(TF_INIT) && $(TF) destroy -input=false -auto-approve
	-cd $(LIVE)/cluster && $(TF_INIT) && $(TF) destroy -input=false -auto-approve
	-cd $(LIVE)/data    && $(TF_INIT) && $(TF) destroy -input=false -auto-approve
	-cd $(LIVE)/network && $(TF_INIT) && $(TF) destroy -input=false -auto-approve
	./scripts/verify-clean.sh

tf-nuke: tf-down
	cd infra/bootstrap && $(TF) init -input=false >/dev/null && $(TF) destroy -input=false -auto-approve
	./scripts/verify-clean.sh --final

tf-test:
	cd infra/modules/encrypted-bucket && $(TF) init -backend=false -input=false >/dev/null && $(TF) test

tf-lint:
	$(TF) fmt -check -recursive infra
	@for d in $$(find infra/live infra/modules -name versions.tf -not -path '*/.terraform/*' -exec dirname {} \;); do \
	  (cd $$d && $(TF) init -backend=false -input=false >/dev/null && TF_VAR_admin_cidr=1.2.3.4/32 $(TF) validate -no-color | head -1) || exit 1; \
	done
