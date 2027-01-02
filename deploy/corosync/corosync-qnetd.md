# Corosync QDevice (`corosync-qnetd`) & 3rd Non-PG `etcd` Witness Runbook (`G.6 #9`)

Applies to topology **`(B)` 2-Node Cluster + External Arbiter**.  
Use placeholder tokens (`<NODE1_NAME>`, `<NODE1_IP>`, `<NODE2_NAME>`, `<NODE2_IP>`, `<WITNESS_NAME>`, `<WITNESS_IP>`, `<CLUSTER_NAME>`) and never embed passwords, keys, or public IPs.

> **Anti-Split-Brain Rule:** The external witness **MUST** be an independent lightweight host (`bare-metal`, separate hypervisor/rack, or remote site). **NEVER** run `corosync-qnetd` or the 3rd `etcd` voter inside a VM hosted on Node 1 or Node 2.

---

## 1. Network & Firewall Matrix (`<SUBNET>`, e.g. `10.200.0.96/28`)

| Service | Protocol / Ports | Endpoints | Purpose |
| --- | --- | --- | --- |
| `corosync-qnetd` | **TCP `5403`** | Nodes ↔ Witness | QDevice `model: net` with NSS TLS (`tls: required`) |
| `corosync` (`knet`) | **UDP `5404–5405`** | Node 1 ↔ Node 2 | Corosync ring transport |
| `etcd` mTLS | **TCP `2379–2380`** | Node 1 ↔ Node 2 ↔ Witness | Client (`2379`) & peer Raft (`2380`) — odd 3-voter quorum |
| Patroni REST | **TCP `8008`** | Node 1 ↔ Node 2 | `failsafe_mode: true` health checks (NO PostgreSQL/Patroni on witness) |

---

## 2. Critical Corosync Configuration Invariants

In `/etc/corosync/corosync.conf` on **both** Node 1 and Node 2:

1. **`two_node` MUST be absent or explicitly `0`.**  
   Combining `two_node: 1` with `quorum.device` is a **fatal Corosync startup error** (also enforced by `fence.ValidateCorosyncQuorumConfig`).
2. **`quorum.device` MUST use `model: net`, `algorithm: ffsplit`, `votes: 1`, and `tls: required`.**
3. **Explicit `wait_for_all` policy:** set `wait_for_all: 1` (recommended cold-start safety so a single rebooting node cannot gain quorum before seeing its peer + arbiter) or document any deliberate override.

```text
quorum {
    provider: corosync_votequorum
    two_node: 0
    wait_for_all: 1
    device {
        model: net
        votes: 1
        net {
            host: <WITNESS_IP>
            port: 5403
            algorithm: ffsplit
            tls: required
        }
    }
}
```

---

## 3. NSS TLS Certificate Setup (`corosync-qdevice-net-certutil`)

`corosync-qnetd` requires **NSS certificate databases** managed via `corosync-qnetd-certutil` / `corosync-qdevice-net-certutil` — **do NOT substitute raw PEM files**.

1. **On the external witness host (`<WITNESS_NAME>`):**

   ```bash
   apt-get install -y --no-install-recommends corosync-qnetd
   corosync-qnetd-certutil -i
   systemctl enable --now corosync-qnetd
   ```

   Copy `/etc/corosync/qnetd/nssdb/qnetd-cacert.crt` securely to `<NODE1_NAME>` (verify SHA-256 fingerprint out-of-band).

2. **On `<NODE1_NAME>` (initialize NSS DB & generate CSR):**

   ```bash
   apt-get install -y --no-install-recommends corosync-qdevice
   corosync-qdevice-net-certutil -i -c /tmp/qnetd-cacert.crt
   corosync-qdevice-net-certutil -r -n <CLUSTER_NAME>
   ```

   Copy `/etc/corosync/qdevice/net/nssdb/qdevice-net-node.crq` securely to `<WITNESS_NAME>`.

3. **On `<WITNESS_NAME>` (sign CSR):**

   ```bash
   corosync-qnetd-certutil -s -c /tmp/qdevice-net-node.crq -n <CLUSTER_NAME>
   ```

   Copy `/etc/corosync/qnetd/nssdb/cluster-<CLUSTER_NAME>.crt` securely back to `<NODE1_NAME>`.

4. **On `<NODE1_NAME>` (import signed cert & export PKCS#12 bundle):**

   ```bash
   corosync-qdevice-net-certutil -M -c /tmp/cluster-<CLUSTER_NAME>.crt
   ```

   Copy `/etc/corosync/qdevice/net/nssdb/qdevice-net-node.p12` securely to `<NODE2_NAME>` (mode `0600`), then delete temporary files from `/tmp/`.

5. **On `<NODE2_NAME>` (initialize NSS DB & import PKCS#12):**

   ```bash
   apt-get install -y --no-install-recommends corosync-qdevice
   corosync-qdevice-net-certutil -i -c /tmp/qnetd-cacert.crt
   corosync-qdevice-net-certutil -m -c /tmp/qdevice-net-node.p12
   ```

   Remove all temporary cert/p12 files from `/tmp/` on all hosts.

6. **Start & enable `corosync-qdevice` after updating `corosync.conf`:**

   ```bash
   corosync-cfgtool -R
   systemctl enable --now corosync-qdevice
   ```

---

## 4. 3rd Non-PG `etcd` Voter on Witness Host

A 2-member `etcd` cluster has **no fault tolerance** (losing either node loses quorum). Deploy a **3rd voting `etcd` member** on `<WITNESS_NAME>` using the same cluster mTLS CA (`TCP 2379–2380`):

- **DO NOT** install PostgreSQL or Patroni on `<WITNESS_NAME>`.
- Bind `etcd` listen URLs strictly to `<WITNESS_IP>` (`--listen-client-urls=https://<WITNESS_IP>:2379`, `--listen-peer-urls=https://<WITNESS_IP>:2380`).
- Enable auto-compaction (`--auto-compaction-mode=periodic --auto-compaction-retention=1h`) and include the witness endpoint in `deploy/etcd/etcd-defrag.sh` (follower-first defrag per `G.6 #7`).
- Verify `etcdctl member list -w table` shows **3 voting members** (`isLearner=false`).

---

## 5. Verification Checklist

```bash
# On Node 1 / Node 2:
corosync-quorumtool -s
# Expect:
#   Flags: Quorate Qdevice   (NOT 2Node)
#   Total votes: 3, Quorum: 2
#   Qdevice row shows Algorithm: ffsplit and flags A (active) / V (vote)

corosync-qdevice-tool -s
etcdctl --endpoints=<ETCD_ENDPOINTS> \
  --cacert=<ETCD_CA_FILE> --cert=<ETCD_CERT_FILE> --key=<ETCD_KEY_FILE> \
  member list -w table

# On Witness:
corosync-qnetd-tool -s
```
