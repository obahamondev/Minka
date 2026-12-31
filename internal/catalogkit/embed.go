package catalogkit

import _ "embed"

//go:embed service.go
var source string

func Source() string { return source }
