# Conftest/OPA: перевіряє JSON плану (`terraform show -json plan.out`).
package main

import rego.v1

# S3-бакет має мати public access block
deny contains msg if {
	some rc in input.resource_changes
	rc.type == "aws_s3_bucket"
	rc.change.actions[_] == "create"
	not has_pab(rc.address)
	msg := sprintf("%s: немає aws_s3_bucket_public_access_block", [rc.address])
}

has_pab(addr) if {
	some rc in input.resource_changes
	rc.type == "aws_s3_bucket_public_access_block"
	startswith(rc.address, trim_suffix(addr, ".aws_s3_bucket.this"))
}

# Жодних 0.0.0.0/0 у вхідних правилах security group
deny contains msg if {
	some rc in input.resource_changes
	rc.type == "aws_vpc_security_group_ingress_rule"
	rc.change.after.cidr_ipv4 == "0.0.0.0/0"
	msg := sprintf("%s: ingress з 0.0.0.0/0", [rc.address])
}

# RDS: шифрування і не публічний
deny contains msg if {
	some rc in input.resource_changes
	rc.type == "aws_db_instance"
	rc.change.after.storage_encrypted != true
	msg := sprintf("%s: storage_encrypted має бути true", [rc.address])
}

deny contains msg if {
	some rc in input.resource_changes
	rc.type == "aws_db_instance"
	rc.change.after.publicly_accessible == true
	msg := sprintf("%s: publicly_accessible має бути false", [rc.address])
}
