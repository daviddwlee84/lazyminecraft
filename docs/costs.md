# Azure subscription costs

```sh
lazyminecraft azure costs family
lazyminecraft azure costs family --limit 100 --json
lazyminecraft azure costs family --dry-run
```

The server ID selects the **whole subscription**, including unrelated resources. The Azure CLI must be signed in with Cost Management read access. The command uses a single read-only [Forecast API](https://learn.microsoft.com/en-us/rest/api/cost-management/forecast/usage) request; it neither starts a VM nor creates a budget. A dry run validates local configuration without contacting Azure.

The report covers the current UTC calendar month, which may differ from your billing cycle. `actual` is reported pre-tax usage to date. `forecast_increment` is the estimated additional cost, not the full month. `projected_total` adds them. Supply `--limit` **in the currency displayed by the first command** to calculate `projected_headroom` (limit minus projected total). Negative headroom indicates projected overspend. No currency conversion is performed.

This estimate is not an Azure credit balance or spending cap. Charges may lag, and newly created resources may not be reflected. Missing amounts and dependent totals are `unknown` (`null` in JSON), never assumed to be zero. If Azure returns HTTP 429, wait before retrying. Avoid frequent polling.
