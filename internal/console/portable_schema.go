package console

import _ "embed"

//go:embed portable.sql
var portableSchema string

const portableTicket = "PILOT-42"
