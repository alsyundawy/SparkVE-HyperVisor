# SparkVE Terraform Integration (`ECO-02` Starter)

This module queries the SparkVE-HyperVisor REST API (`/api/health`, `/api/cluster/overview`) using the standard `hashicorp/http` provider. Pass credentials strictly via environment variable:

```bash
export TF_VAR_endpoint="https://sparkve.example.com"
export TF_VAR_bearer_token="<scoped-api-token>"
terraform init
terraform plan
```

> Full CRUD Terraform Plugin Framework provider binary (`terraform-provider-sparkve`) remains tracked under `ECO-02` in `SPARKVE-HYPERVISOR-2027-MASTER_TASK_LIST_PLAN.md`.
