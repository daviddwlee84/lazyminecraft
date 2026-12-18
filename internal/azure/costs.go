package azure

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// CostReport is subscription-wide. A missing amount is not a zero charge.
type CostReport struct {
	Month     string   `json:"month_utc"`
	Currency  string   `json:"currency"`
	Actual    *float64 `json:"actual"`
	Forecast  *float64 `json:"forecast_increment"`
	Projected *float64 `json:"projected_total"`
	Limit     *float64 `json:"limit,omitempty"`
	Remaining *float64 `json:"projected_headroom"`
	Note      string   `json:"note"`
}

func (r CostReport) String() string {
	amount := func(v *float64) string {
		if v == nil {
			return "unknown"
		}
		return fmt.Sprintf("%s %.2f", r.Currency, *v)
	}
	text := fmt.Sprintf("Subscription costs • %s UTC (pre-tax)\nActual: %s\nForecast (additional): %s\nProjected total: %s", r.Month, amount(r.Actual), amount(r.Forecast), amount(r.Projected))
	if r.Limit != nil {
		text += fmt.Sprintf("\nUser limit: %s\nProjected headroom: %s", amount(r.Limit), amount(r.Remaining))
	}
	return text + "\n" + r.Note
}

type costResponse struct {
	Properties struct {
		Columns  []struct{ Name string }
		Rows     [][]any
		NextLink string
	}
}

// Costs asks the Forecast API for both buckets in one read-only request.
func Costs(ctx context.Context, t Target, limit *float64) (CostReport, error) {
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	body := fmt.Sprintf(`{"type":"Usage","timeframe":"Custom","timePeriod":{"from":"%s","to":"%s"},"dataset":{"granularity":"None","aggregation":{"totalCost":{"name":"PreTaxCost","function":"Sum"}}},"includeActualCost":true,"includeFreshPartialCost":true}`, start.Format(time.RFC3339), start.AddDate(0, 1, 0).Add(-time.Second).Format(time.RFC3339))
	url := "https://management.azure.com/subscriptions/" + t.Subscription + "/providers/Microsoft.CostManagement/forecast?api-version=2025-03-01"
	var reply costResponse
	if err := query(ctx, t, &reply, "rest", "--method", "post", "--url", url, "--body", body); err != nil {
		if strings.Contains(err.Error(), "429") || strings.Contains(strings.ToLower(err.Error()), "too many requests") {
			return CostReport{}, errors.New("Azure Cost Management rate limited (429); retry later. Costs and credit balance unknown")
		}
		return CostReport{}, fmt.Errorf("subscription costs unavailable: %w", err)
	}
	return reply.report(start.Format("2006-01"), limit)
}

func (reply costResponse) report(month string, limit *float64) (CostReport, error) {
	r := CostReport{Month: month, Limit: limit, Note: "Subscription-wide estimate, not a verified credit balance. Costs may lag."}
	p := reply.Properties
	if p.NextLink != "" {
		return r, errors.New("incomplete Azure forecast; refusing a partial total")
	}
	cols := make(map[string]int)
	for i, col := range p.Columns {
		cols[col.Name] = i
	}
	for _, name := range []string{"PreTaxCost", "CostStatus", "Currency"} {
		if _, ok := cols[name]; !ok {
			return r, fmt.Errorf("missing Azure forecast column %s", name)
		}
	}
	seen := map[string]bool{}
	for _, row := range p.Rows {
		if len(row) != len(p.Columns) {
			return r, errors.New("invalid Azure forecast row")
		}
		currency, _ := row[cols["Currency"]].(string)
		if !regexp.MustCompile(`^[A-Z]{3}$`).MatchString(currency) || (r.Currency != "" && currency != r.Currency) {
			return r, errors.New("missing or mixed Azure forecast currencies")
		}
		r.Currency = currency
		status, _ := row[cols["CostStatus"]].(string)
		if seen[status] || (status != "Actual" && status != "Forecast") {
			return r, errors.New("ambiguous Azure forecast buckets")
		}
		seen[status] = true
		cost, ok := row[cols["PreTaxCost"]].(float64)
		if !ok {
			continue
		}
		if status == "Actual" {
			r.Actual = &cost
		} else {
			r.Forecast = &cost
		}
	}
	if r.Actual == nil || r.Forecast == nil {
		r.Note += " Incomplete actuals or forecast; no total available."
		return r, nil
	}
	total := *r.Actual + *r.Forecast
	r.Projected = &total
	if limit != nil {
		remaining := *limit - total
		r.Remaining = &remaining
	}
	return r, nil
}
