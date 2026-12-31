package main

import (
	"flag"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/engine"
	"github.com/obahamondev/Minka/internal/workflow"
)

// This command compiles only public settings. It never opens a worker,
// credential, state directory, tracker client or publishing connection.
func checkProject(args []string) error {
	f := flag.NewFlagSet("project", flag.ContinueOnError)
	path := f.String("config", "", "reviewed project JSON with no credentials")
	graph := f.String("workflow", "", "reviewed preview or production graph")
	if e := f.Parse(args); e != nil {
		return e
	}
	if f.NArg() != 0 || *path == "" || *graph == "" {
		return domain.ErrInvalid
	}
	var p engine.Project
	if e := jsonFile(*path, &p); e != nil {
		return e
	}
	raw, e := inputFile(*graph, nil)
	if e != nil {
		return e
	}
	w, e := workflow.Parse(raw)
	if e != nil {
		return e
	}
	report, e := p.Check(w)
	if e != nil {
		return e
	}
	return printJSON(report)
}
