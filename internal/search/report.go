package search

import (
	_ "embed"
	"html/template"
	"io"
	"strings"
)

//go:embed report.html
var reportHTML string

func Report(w io.Writer, rows []Result) error {
	return ReportWithStats(w, rows, "")
}

func ReportWithStats(w io.Writer, rows []Result, stats string) error {
	t, err := template.New("report").Funcs(template.FuncMap{
		"join":   strings.Join,
		"artist": func(c Candidate) string { return c.Track.Recording().Artist },
	}).Parse(reportHTML)
	if err != nil {
		return err
	}
	return t.Execute(w, struct {
		Rows  []Result
		Stats string
	}{rows, stats})
}
