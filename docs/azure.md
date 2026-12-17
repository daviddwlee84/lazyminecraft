# Azure: one dedicated VM per server

This adapter targets public Azure, x86-64 Ubuntu 24.04 and an IPv4 client network. A **new dedicated resource group** is required. Creating it and assigning container-scoped RBAC require permission to create those resources and role assignments. Use the Azure CLI with Bicep installed, authenticate with `az login`, and check the intended subscription ID. Never put Azure tokens or private keys in TOML.

Add a host to the config and set the corresponding server's `host = "cloud"`. Replace all illustrative values, especially the two documentation IP ranges with your real public source networks. `/32` allows a single address. Use an absolute local path to a **public** key.

```toml
[hosts.cloud]
ssh = "mc-cloud"

[hosts.cloud.azure]
subscription = "00000000-0000-0000-0000-000000000000"
group = "example-game-rg"
vm = "example-game"
region = "japaneast"
storage = "replacewithuniquename"
ssh_key_file = "/home/example/.ssh/id_ed25519.pub"
admin_cidr = "192.0.2.1/32"
game_cidr = "198.51.100.1/32"
```

For server `family`, set `dir = "/srv/lazyminecraft/family"`, `repository = "azure:backups:/family"` and `password_file = "/home/mcadmin/.restic-family"` in its server table. The password file lives on the VM; retain a second copy of the password in an independent secret store. The VM's system-assigned identity receives Storage Blob Data Contributor only on the `backups` container. Shared keys and anonymous blob access are disabled. This is not a private endpoint. The VM can write and delete backups; the container is not immutable.

## Opt-in smoke test (billable after apply)

1. Run `azure plan` for the target with expected online hours, players, view distance and **uncompressed** world size. Compare regions explicitly. The initial 2 vCPU / 8 GiB recommendation assumes a small single world. Mods, more than five players or higher view distance move the recommendation to 4 vCPU / 16 GiB. Test actual latency, memory pressure, tick time and storage under load. [Retail prices](https://learn.microsoft.com/en-us/rest/api/cost-management/retail-prices/azure-retail-prices) exclude negotiated discounts. Budget checks cover compute alone; estimate disks, IP, storage, operations and egress separately. SKU and family/regional quota checks do not guarantee capacity.
2. Review `azure apply` before confirming. This creates a **running** VM, a persistent SSD and OS disk, static public IP, NSG (SSH plus Java TCP 25565 or Bedrock UDP 19132 plus TCP 19132 on BDS 1.26.50+ for NetherNet signaling), and a private Blob container. If interrupted, inspect the group before retrying. Identical parameters reuse a completed deployment; changing them does not resize or replace an existing deployment. Verify any partial resources and their billing in the portal.
3. Point the `mc-cloud` OpenSSH alias to the returned address as `mcadmin`. Verify the SSH host key independently and confirm the alias connects to **the same VM** that the Azure block identifies. Run `ssh mc-cloud 'cloud-init status --wait && mountpoint /srv/lazyminecraft && docker compose version && restic version'`. Reconnect if the Docker group was just added. Do not deploy to a missing mount. Allow time for RBAC propagation. Provision the restic password file with mode `0600` outside the deployment directory. For manual restic operations set `AZURE_ACCOUNT_NAME` to the storage name, `RESTIC_REPOSITORY` to the repository above, and `RESTIC_PASSWORD_FILE` to the password path.
4. Start with a disposable world. Verify allowed players can join, test an hourly backup, then leave the game and use `stop`. Confirm a new full snapshot and **PowerState/deallocated** in Azure. On any failure, check both the last snapshot and VM billing. `Stopped` still incurs compute charges. Disks, IP, Blob and bandwidth can still incur charges [after deallocation](https://learn.microsoft.com/en-us/azure/virtual-machines/states-billing).
5. Start again, verify a known world marker, then rehearse recovery to an empty destination. A different VM needs a separate role assignment on the source container and the original password to read that repository. Keep the source offline during cutover. Backups survive VM deletion but **not resource-group deletion**: retain a tested copy outside the group before any cleanup. No automatic resource deletion or idle shutdown is provided.
