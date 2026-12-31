package cataloghost

import _ "embed"

//go:embed host.go
var source string

func Source() string { return source }
