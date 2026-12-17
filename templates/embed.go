package templates

import "embed"

//go:embed compose/* backup/*
var Files embed.FS
