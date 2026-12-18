package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
)

func TestCostsCommand(t *testing.T) {
	d := t.TempDir()
	t.Setenv("PATH", d)
	t.Setenv("CALLED", filepath.Join(d, "calls"))
	path := filepath.Join(d, "test.toml")
	if err := os.WriteFile(path, []byte(`[hosts.cloud]
ssh="example"
[hosts.cloud.azure]
subscription="trial"
[servers.lab]
host="cloud"
world="test"
dir="/srv/lazyminecraft/lab"
version="1.21.4"
edition="java"
players="Example"
password_file="/test/password"
repository="azure:backups:/lab"
`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "az"), []byte(`#!/bin/sh
: > "$CALLED"
case "$*" in
'rest --method post --url https://management.azure.com/subscriptions/trial/providers/Microsoft.CostManagement/forecast?'*'"includeActualCost":true'*'--subscription trial '*) ;;
*) exit 42;;
esac
printf '%s' '{"properties":{"columns":[{"name":"PreTaxCost"},{"name":"CostStatus"},{"name":"Currency"}],"rows":[[10,"Actual","EUR"],[24,"Forecast","EUR"]]}}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	for _, preview := range []bool{true, false} {
		cloud := &cobra.Command{Use: "azure"}
		machine := true
		addCosts(cloud, &path, &machine, &preview)
		var output bytes.Buffer
		cloud.SetOut(&output)
		cloud.SetArgs([]string{"costs", "lab", "--limit", "40"})
		if err := cloud.Execute(); err != nil {
			t.Fatal(err)
		}
		if !json.Valid(output.Bytes()) {
			t.Fatal(output.String())
		}
		if preview {
			if _, err := os.Stat(os.Getenv("CALLED")); !os.IsNotExist(err) {
				t.Fatal("dry-run called az")
			}
		} else if !bytes.Contains(output.Bytes(), []byte(`"projected_headroom":6`)) {
			t.Fatal(output.String())
		}
	}
}
