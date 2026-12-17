// Package azuretemplates ships the deployable Bicep source and its cloud-init dependency.
package azuretemplates

import "embed"

//go:embed main.bicep cloud-init.yaml
var Files embed.FS
