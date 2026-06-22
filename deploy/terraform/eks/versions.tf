terraform {
  required_version = ">= 1.6"
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.60"
    }
  }
  # For real use, store state remotely (S3 + DynamoDB lock) instead of locally:
  # backend "s3" {
  #   bucket         = "my-tfstate-bucket"
  #   key            = "fooddash/eks.tfstate"
  #   region         = "ap-south-1"
  #   dynamodb_table = "terraform-locks"
  # }
}

provider "aws" {
  region = var.region
}
