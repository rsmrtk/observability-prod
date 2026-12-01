k8s_version         = "1.34"
node_instance_types = ["m7i-flex.large"]
node_capacity_type  = "SPOT"
# admin_cidr передається TF_VAR_admin_cidr (Makefile), не комітиться
