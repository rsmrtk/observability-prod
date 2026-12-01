output "nodes" {
  value = { for k, i in aws_instance.node : k => { id = i.id, ip = i.private_ip, group = var.nodes[k].group } }
}
