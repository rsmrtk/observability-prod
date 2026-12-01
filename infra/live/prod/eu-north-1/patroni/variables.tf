variable "region" {
  type    = string
  default = "eu-north-1"
}

variable "name" {
  type    = string
  default = "prod-sim"
}

variable "nodes" {
  description = "db1/db2: Postgres+Patroni+etcd; mon1: третій член etcd + HAProxy"
  type = map(object({
    type   = string
    subnet = number
    group  = string
  }))
  default = {
    db1  = { type = "t3.small", subnet = 0, group = "db" }
    db2  = { type = "t3.small", subnet = 1, group = "db" }
    mon1 = { type = "t3.micro", subnet = 0, group = "monitoring" }
  }
}
