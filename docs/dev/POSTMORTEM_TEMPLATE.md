# Blameless Postmortem Template (`sla_incidents.postmortem_ref`)

> **PRR Traceability:** `G.5 #12.2` — Store finalized postmortems and record the document reference in `sla_incidents.postmortem_ref`. Focus on systems, guardrails, and conditions — never blame individuals.

## Metadata

| Field | Value |
| --- | --- |
| **Incident ID (`sla_incidents.id`)** | `<INCIDENT_ID>` |
| **Title** | `<CONCISE_SYMPTOM_BASED_TITLE>` |
| **Status** | `Draft` / `In Review` / `Final` |
| **Severity (`sev1`–`sev4`)** | `sev1` / `sev2` / `sev3` / `sev4` |
| **Plane (`control` / `data`)** | `control` / `data` |
| **Affected Service / Pool** | `<SERVICE_KEY_OR_POOL_ID>` |
| **Affected Guests (`affected_guests`)** | `<VM/CT IDs or none>` |
| **Detected At (`detected_at`, UTC)** | `<YYYY-MM-DDTHH:MM:SSZ>` |
| **Acknowledged At (`acknowledged_at`, UTC)** | `<YYYY-MM-DDTHH:MM:SSZ>` |
| **Resolved At (`resolved_at`, UTC)** | `<YYYY-MM-DDTHH:MM:SSZ>` |
| **Authors / Facilitator** | `<PRIMARY_HANDLE>`, `<REVIEWER_HANDLE>` |

## Executive Summary

Summarize user/guest impact, duration, proximate trigger, immediate mitigation, and whether any data loss, split-brain, or security boundary impact occurred.

## Triggers Requiring a Postmortem

- Any `sev1` or `sev2` incident.
- Control-plane or data-plane outage exceeding 15 minutes.
- Any fencing event, split-brain, backup/restore failure, data loss, or security event.
- Near-misses exposing a novel failure mode or manual lock intervention (`sparkve-cli lock force-unlock`).

## Timeline (All Times UTC)

| Timestamp (UTC) | Event / Evidence |
| --- | --- |
| `<HH:MM>` | Change or trigger observed |
| `<HH:MM>` | First alert fired (`<ALERT_NAME>`) |
| `<HH:MM>` | On-call acknowledged (`<HANDLE>`) |
| `<HH:MM>` | Mitigation started (link runbook chapter `docs/manual/`) |
| `<HH:MM>` | Service verified healthy (`sparkve-cli health`, `audit-verify`) |

## Impact & Error Budget Burn

- **Control Plane Impact:** `<API availability / console / scheduling impact>`
- **Data Plane Impact:** `<Running VM/CT disruption, I/O stall, or none>`
- **Error Budget Consumed:** `<minutes / % of rolling 30d budget>`
- **Redacted Evidence Attached:** `<support-bundle archive ID, dashboard snapshot>` (never attach secrets, tokens, private keys, or public IPs)

## Root Cause & Contributing Factors

### What Happened

Describe the concrete failure chain observed in logs, metrics, and host state.

### 5 Whys Analysis

1. **Why?** `<Immediate symptom>`
2. **Why?** `<Underlying condition>`
3. **Why?** `<Process, config, or architecture gap>`
4. **Why?** `<Detection or test coverage gap>`
5. **Why?** `<Systemic guardrail missing>`

### Contributing Factors

- `<Factor 1>`
- `<Factor 2>`

## Detection & Response Review

- **What Worked:** `<alerts, runbooks, isolation boundaries, fail-closed guards>`
- **What Did Not Work / Gaps:** `<thresholds, missing runbook steps, delayed correlation>`
- **Where We Got Lucky:** `<risks that did not escalate this time>`

## Action Items

| Priority | Action | Type (`Prevent`/`Detect`/`Mitigate`) | Owner | Due Date | Ticket |
| --- | --- | --- | --- | --- | --- |
| `P0` | `<Concrete systemic fix>` | `Prevent` | `<HANDLE>` | `<YYYY-MM-DD>` | `<TICKET_ID>` |
| `P1` | `<Alert or runbook update>` | `Detect` | `<HANDLE>` | `<YYYY-MM-DD>` | `<TICKET_ID>` |
| `P2` | `<Automation or test coverage>` | `Mitigate` | `<HANDLE>` | `<YYYY-MM-DD>` | `<TICKET_ID>` |

## Verification & Closure

- [ ] Redacted diagnostic bundle reviewed (zero credentials or unredacted PII).
- [ ] `sla_incidents.postmortem_ref` updated with this document's reference.
- [ ] Linked runbook chapter in [`docs/manual/`](../manual/README.md) updated if needed.
- [ ] Action items scheduled and assigned to named owners.
