# Follow-up from platform-sealing after v2.10.0

`platform-sealing` now requires `platform-gincommon/v2` **v2.10.0** and uses the registry entries, the `library` value and `SetSpanAttribute` from the first hand-off. Its real scrape (built through `ObservabilityMiddlewares` and `NewShared*Vec`) is validated against this registry by `TestMetricsStandard_ScrapeValidates` and `TestSealing_InitMetrics_FailsSoft`. Thank you. One defect is left here (the dependency description was already updated in v2.10.0).

## 1. `reason=""` is reported as outside the vocabulary (defect)

The entry for `platform_sealing_operations_total` says "reason is empty when outcome=success", but its `label_values.reason` list has no empty value, so `ValidateFamilies` reports, for every successful call:

```
error [label-value] platform_sealing_operations_total: label reason="" is outside the vocabulary
```

`platform-sealing` allows exactly this finding in its tests until it is settled. Pick one:

- **Preferred:** the validator accepts an empty value for a label whose entry documents it as empty (add a flag on the label, or treat an empty value as valid whenever the help says so). No change in what `platform-sealing` emits.
- Or give the success case a listed value such as `none`. That changes the series `platform-sealing` emits, so tell us and we change it in one commit.

## Ratified

The three `platform_sealing_*` entries are `approved` (2026-12-12; unreleased until the next gincommon release). Ratification did not change anything `platform-sealing` does: names, labels and values are as proposed.
