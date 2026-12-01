data "aws_iam_policy_document" "assume" {
  statement {
    actions = ["sts:AssumeRole"]
    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

data "aws_iam_policy_document" "ansible_bucket" {
  statement {
    actions   = ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:ListBucket", "s3:GetBucketLocation"]
    resources = ["arn:aws:s3:::${local.ssm_bucket}", "arn:aws:s3:::${local.ssm_bucket}/*"]
  }
  statement {
    actions   = ["kms:Decrypt", "kms:GenerateDataKey"]
    resources = [local.in["data/kms_key_arn"]]
  }
}

resource "aws_iam_role" "node" {
  name               = "${var.name}-patroni-node"
  assume_role_policy = data.aws_iam_policy_document.assume.json
}

resource "aws_iam_role_policy_attachment" "ssm" {
  role       = aws_iam_role.node.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_role_policy" "ansible_bucket" {
  name   = "ansible-ssm-bucket"
  role   = aws_iam_role.node.id
  policy = data.aws_iam_policy_document.ansible_bucket.json
}

resource "aws_iam_instance_profile" "node" {
  name = "${var.name}-patroni-node"
  role = aws_iam_role.node.name
}
