# Провайдери налаштовуються лише в root. default_tags ставить теги на все.
provider "aws" {
  region = var.region
  default_tags {
    tags = local.tags
  }
}
