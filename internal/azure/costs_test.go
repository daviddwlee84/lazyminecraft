package azure

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCostReport(t *testing.T) {
	for _, tc := range []struct {
		name, rows string
		malformed  bool
	}{
		{"full", `["USD","Forecast",15.25],["USD","Actual",0]`, false},
		{"missing", `["USD","Actual",4]`, false},
		{"unknown", `["USD","Actual",null],["USD","Forecast",8]`, false},
		{"mixed", `["USD","Actual",3],["EUR","Forecast",8]`, true},
		{"duplicate", `["USD","Actual",3],["USD","Actual",8]`, true},
		{"short", `["USD","Actual"]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var response costResponse
			if err := json.Unmarshal([]byte(`{"properties":{"columns":[{"name":"Currency"},{"name":"CostStatus"},{"name":"PreTaxCost"}],"rows":[`+tc.rows+`]}}`), &response); err != nil {
				t.Fatal(err)
			}
			limit := 10.0
			r, err := response.report("2030-01", &limit)
			if (err != nil) != tc.malformed {
				t.Fatal(r, err)
			}
			if tc.name == "full" {
				if r.Remaining == nil || *r.Remaining != -5.25 || *r.Actual != 0 || *r.Forecast != 15.25 {
					t.Fatal(r)
				}
			} else if r.Projected != nil || r.Remaining != nil {
				t.Fatal(r)
			}
		})
	}
}

func TestCostRateLimit(t *testing.T) {
	d := t.TempDir()
	t.Setenv("PATH", d)
	if err := os.WriteFile(filepath.Join(d, "az"), []byte(`#!/bin/sh
printf 'ERROR: Too Many Requests (429)' >&2
exit 1
`), 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := Costs(t.Context(), Target{Subscription: "trial"}, nil); err == nil || !strings.Contains(err.Error(), "retry later") {
		t.Fatal(err)
	}
}
