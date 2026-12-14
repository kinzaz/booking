# Week 20 Managed Kubernetes Terraform root

This root owns only the disposable `tickets-week20` Managed Kubernetes lab,
its node network/subnet, router, both router interfaces and one worker node group.
It uses the S3 state key `week20-mks/terraform.tfstate`, separate from staging
and production states. Existing PostgreSQL, Redis and VM resources are not
Terraform resources in this root.

Run from the repository root with the existing credential wrapper:

```bash
scripts/terraform --environment week20-mks init
scripts/terraform --environment week20-mks plan
scripts/terraform --environment week20-mks apply
```

To remove this lab, review the plan before applying:

```bash
scripts/terraform --environment week20-mks plan -destroy
scripts/terraform --environment week20-mks destroy
```

Destroy removes the cluster and its lab network; any application data stored
inside the cluster is lost. The staging PostgreSQL is outside this state and
must be checked separately. Do not select the staging Terraform root to delete
the lab. The staging subnet gateway, PostgreSQL and its firewall rule belong
to the staging state and remain after this lab is destroyed. Deleting the lab
also detaches the staging subnet from its router.

## Resume after a break

1. Run `scripts/terraform --environment week20-mks plan`, then
   `scripts/terraform --environment week20-mks apply`. Confirm only lab
   resources are created.
2. Download a **new** kubeconfig for `tickets-week20` from Selectel. Save it
   outside Git, for example `~/Downloads/tickets-week20.yaml`, and run
   `chmod 600 ~/Downloads/tickets-week20.yaml`.
3. Check `kubectl --kubeconfig ~/Downloads/tickets-week20.yaml get nodes`.
4. Restore the registry integration, namespace, and ConfigMap:
   `TICKETS_KUBECONFIG=~/Downloads/tickets-week20.yaml scripts/ansible-week20 --bootstrap`.
5. Recreate the CA and runtime Secret, and verify grants/TLS against the
   PostgreSQL that stayed up during the break:
   `TICKETS_KUBECONFIG=~/Downloads/tickets-week20.yaml scripts/ansible-week20 --grant-db`.
6. Resume the app deployment with
   `TICKETS_KUBECONFIG=~/Downloads/tickets-week20.yaml scripts/ansible-week20`.

The grant playbook prompts for the existing PostgreSQL owner and runtime
passwords. Run `--migrate-db` first only if the PostgreSQL itself was recreated.
Do not copy those passwords or the kubeconfig into Git.
The managed PostgreSQL and staging VMs continue to exist and may continue to
incur charges while this Kubernetes lab is deleted.
