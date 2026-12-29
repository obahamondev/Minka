package console

import _ "embed"

//go:embed portable.sql
var portableSchema string

const portableTicket = "PILOT-42"

//go:embed catalog.sql
var catalogSchema string

const catalogTicket = "CAT-18"

func observedTicket(id string) bool {
	return id == portableTicket || id == catalogTicket
}
