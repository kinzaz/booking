provider "aws" {
  alias  = "selectel_s3"
  region = "ru-3"

  endpoints {
    s3 = "https://s3.ru-3.storage.selcloud.ru"
  }

  skip_credentials_validation = true
  skip_region_validation      = true
  skip_requesting_account_id  = true
  skip_metadata_api_check     = true
}

resource "aws_s3_bucket" "backups" {
  provider      = aws.selectel_s3
  region        = "ru-3"
  bucket        = "tickets-pg-backups-lab-274400"
  force_destroy = false
}