# Hand-off from platform-encryption: register the metrics (PE-OQ-9)

`platform-encryption` (`github.com/BCBP-SOLUTIONS-FZC-LLC/platform-encryption`, `v0.1.0-rc.1`, Go; a Python port, `platform-encryption-py`, follows the same protocol) is the shared envelope-encryption library of the Tender subsystem. Its metrics are Tier 1, built only through `NewShared*Vec`, and **none of them can be exported until this registry has an entry for them**: `NewShared*Vec` refuses an unknown name, `encryption.InitMetrics()` returns a `RegistrationWarning` for each, and the library keeps working without exporting them. Adopters (Tender Service, Company Records, Domain Profile, Ingestion) cannot ratify their dashboards or alerts until then.

This is the same route `platform-sealing` took (hand-off, `proposed` in v2.10.0, `approved` on 2026-12-12). Everything is additive; nothing existing changes meaning.

## What we ask for

Five changes to `internal/obsregistry/registry.json`, then `make metrics-inventory`.

| # | Change | Kind |
|---|---|---|
| 1 | Add `platform_encryption_operations_total` | new `proposed` entry |
| 2 | Add `platform_encryption_duration_seconds` | new `proposed` entry |
| 3 | Add `platform_encryption_decrypt_failures_total` | new `proposed` entry |
| 4 | Extend the description of `platform_dependency_request_seconds` with this library's OpenBao operations | text edit |
| 5 | Add `platform-encryption` and `platform-encryption-py` to the `library` label values | vocabulary edit |

No new label, bucket preset, domain or label vocabulary is needed: the labels are `operation`, `outcome`, `reason` (all existing), and the duration uses the existing `request_duration` preset.

### 1–3. The three entries

Owner `platform-encryption`, `tier: platform`, `status: proposed`. Copy as is (`governance_notes` is a suggestion; reword as you see fit):

```json
{
  "name": "platform_encryption_operations_total",
  "tier": "platform",
  "owner": "platform-encryption",
  "type": "counter",
  "status": "proposed",
  "help": "One per public call of platform-encryption, by operation, outcome (success, error) and bounded reason. reason is empty when outcome=success.",
  "labels": [
    "operation",
    "outcome",
    "reason"
  ],
  "label_values": {
    "operation": [
      "encrypt",
      "decrypt_batch",
      "datakey",
      "unwrap",
      "rebind",
      "hmac",
      "key_read",
      "open_object",
      "destroy",
      "reapply",
      "exists"
    ],
    "outcome": [
      "success",
      "error"
    ],
    "reason": [
      "",
      "engine_unavailable",
      "key_missing",
      "context_mismatch",
      "key_misconfigured",
      "tampered",
      "invalid_input",
      "access_denied",
      "protocol_error",
      "timeout",
      "canceled",
      "unknown"
    ]
  },
  "aggregation": "Error ratio: sum by (domain, service, operation) (rate(platform_encryption_operations_total{outcome=\"error\"}[5m])) / sum by (domain, service, operation) (rate(platform_encryption_operations_total[5m])).",
  "cardinality": "operation (11) × outcome (2) × reason (11 + empty). No tenant id, key name, table, row id, ciphertext or free text is ever a label value.",
  "governance_notes": "Owned by platform-encryption (hand-off docs/observability/handoff-platform-encryption.md, 2026-12-16). Proposed: names, labels and the reason vocabulary await observability governance. outcome uses the registry enum (success|error); reason is empty when outcome=success, as for platform_sealing_operations_total."
}
```

```json
{
  "name": "platform_encryption_duration_seconds",
  "tier": "platform",
  "owner": "platform-encryption",
  "type": "histogram",
  "unit": "seconds",
  "buckets": "request_duration",
  "status": "proposed",
  "help": "Wall time of one public call of platform-encryption, by operation, including retries and batch splitting.",
  "labels": [
    "operation"
  ],
  "label_values": {
    "operation": [
      "encrypt",
      "decrypt_batch",
      "datakey",
      "unwrap",
      "rebind",
      "hmac",
      "key_read",
      "open_object",
      "destroy",
      "reapply",
      "exists"
    ]
  },
  "aggregation": "p99: histogram_quantile(0.99, sum by (le, domain, service, operation) (rate(platform_encryption_duration_seconds_bucket[5m]))).",
  "cardinality": "operation (11) × the request_duration buckets.",
  "governance_notes": "Owned by platform-encryption (hand-off docs/observability/handoff-platform-encryption.md, 2026-12-16). Proposed: names, labels and the reason vocabulary await observability governance. outcome uses the registry enum (success|error); reason is empty when outcome=success, as for platform_sealing_operations_total."
}
```

```json
{
  "name": "platform_encryption_decrypt_failures_total",
  "tier": "platform",
  "owner": "platform-encryption",
  "type": "counter",
  "status": "proposed",
  "help": "Classified decrypt failures per item or object part, counted once by the layer that finalises the class (the transit adapter for batch items, the envelope reader for parts). A whole-call failure is not multiplied by batch size.",
  "labels": [
    "reason"
  ],
  "label_values": {
    "reason": [
      "engine_unavailable",
      "key_missing",
      "context_mismatch",
      "tampered"
    ]
  },
  "aggregation": "sum by (domain, service, reason) (rate(platform_encryption_decrypt_failures_total[5m])).",
  "cardinality": "reason (4).",
  "governance_notes": "Owned by platform-encryption (hand-off docs/observability/handoff-platform-encryption.md, 2026-12-16). Proposed: names, labels and the reason vocabulary await observability governance. outcome uses the registry enum (success|error); reason is empty when outcome=success, as for platform_sealing_operations_total."
}
```

Notes for review:

- **Names.** `platform_encryption_*` names a *capability* (like `platform_sealing_*`, approved), not a service, so naming rule 1 is respected: the same semantics hold for every adopter in every domain, and differentiation is by the central `domain`, `service` and `environment` labels. If governance prefers a different prefix, only the three constants in `internal/obsregistry/registry.go` change.
- **`outcome`** uses the registry enum `success|error` (never `failure`: the library has no business-rejection outcome; a rejected input is `error` with `reason="invalid_input"`).
- **Empty `reason`** on success follows `platform_sealing_operations_total` and needs the v2.10.1 rule (a `label_values` list may document an empty value). The values are listed exactly, including `""`.
- **`decrypt_failures_total`** counts a *classified item or object part*, once, at the layer that finalises the class; a whole-call failure is in `operations_total`, never multiplied by batch size. Its four reasons are a subset of the operations reasons, as the library's tests assert.
- **Cardinality.** At most 11 × 2 × 11 series for operations, 11 histograms, 4 failure series, per service instance. No tenant, key name, table, row id, ciphertext or hash is ever a label value (asserted by the library's tests on a real scrape).

### 4. `platform_dependency_request_seconds`: description only

The entry has no `label_values` and describes the operation set in its help text. `dependency="openbao"` is already emitted by `platform-sealing` (`login`, `sign`, `keys`, `chain`); this library emits the same dependency from its own transit client with these operations: `login, encrypt, decrypt, datakey, hmac, keys, config, delete` (`login` also covers token renewal, `keys` is a key read, `config` and `delete` are the departure client only). Suggested change to the sentence that lists the dependencies:

> … or a platform-sealing dependency — OpenBao (login, sign, keys, chain), a timestamp authority (stamp, anchor) or the revocation augmenter (extend) — **or a platform-encryption dependency — OpenBao transit (login, encrypt, decrypt, datakey, hmac, keys, config, delete)** — by outcome. …

`login` and `keys` therefore mean the same in both libraries and aggregate together by design. The operation label stays far below its `max_values` of 100.

### 5. `library` label values

Add `platform-encryption` and `platform-encryption-py` (two values; separate version streams, as for `platform-pgcommon-py`). Without them `metricslint check` reports `platform_library_info: label library="platform-encryption" is outside the vocabulary` (we verified this). The `platform_library_info` entry itself needs no change; you may add this library to the governance note next to `platform-audit` and `platform-sealing`.

## How we validated (so you can reproduce)

`make metrics-lint` in `platform-encryption` builds `metricslint` from the pinned `platform-gincommon` (v2.10.2), merges your `registry.json` with our `docs/observability/registry-entries.json` (entries 1–3 plus the `library` value of change 5), and runs `metricslint check` on a real Prometheus scrape of every metric the library emits (`TestStandard_Scrape`: all five names, central const labels, a representative workload including a failed decrypt and a tampered object). Result today: **5 metrics checked, 0 errors, 5 warnings** (all "proposed"). It then runs `metricslint refs` over the library's docs and runbooks: 0 findings.

After your change lands, nothing in that command should need the merge any more: it only adds an entry that is not already in your registry.

## Release and downstream

- **Versioning.** Additive (three proposed entries, two vocabulary values, one description): a MINOR release on `/v2`. Existing services are unaffected.
- **`platform-encryption` after the release.** We raise our minimum from `v2.10.0` to the release that carries the entries (a service on an older gincommon only gets the `RegistrationWarning`s and encryption keeps working), then flip our own `Status` to `approved` once governance ratifies, and regenerate our docs.
- **`platform-fastapicommon`** must re-vendor `registry.json` before `platform-encryption-py` can use the three names or `library="platform-encryption-py"` (the Python library builds its collectors with `new_shared_*` from the same entries). We have not touched that repository.
- **Alerts.** None depends on these metrics. The proposed alerts in our `docs/observability/runbooks.md` stay disabled until the entries are `approved`.

## Questions for governance

1. Is a capability prefix (`platform_encryption_*`) acceptable as it was for `platform_sealing_*`?
2. Are the reason vocabularies (11 operation reasons, 4 failure reasons) acceptable as listed, or should any be merged?
3. May `platform_dependency_request_seconds` carry both libraries' OpenBao operations under `dependency="openbao"`, or should this library use a distinct dependency name (for example `openbao_transit`)? We prefer the shared name: the series describe the same server and the operation names mostly coincide.

## Checklist for the change

- [ ] `registry.json`: three entries, `library` values, dependency description
- [ ] `make metrics-inventory` (regenerates `docs/observability/metric-registry.md`)
- [ ] `make metrics-lint`-equivalent in this repo (`go run ./cmd/metricslint registry`) passes
- [ ] `CHANGELOG.md` entry (a MINOR; note that `platform-fastapicommon` must re-vendor the registry)
- [ ] Tell `platform-encryption` the release tag and the ratification outcome
