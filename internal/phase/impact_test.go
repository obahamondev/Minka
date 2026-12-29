package phase

import (
	"slices"
	"testing"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
)

func TestReviewImpactClosure(t *testing.T) {
	d, p, s := reviewExample(t)
	before, _, m := renderExample(t, d, p, s)
	for _, tc := range []struct {
		name                string
		change              func(*Design)
		tasks, checks, kept []string
	}{
		{"edge", func(d *Design) {
			d.Review.Architecture.Edges[0].Purpose = "Return a useful missing result to the caller."
		},
			[]string{"route"}, []string{"lookup-existing", "lookup-missing"}, []string{"expand"}},
		{"dependency", func(d *Design) { d.Criteria[2].Expected = "Both readers retain access after expansion" },
			[]string{"expand", "route"}, []string{"lookup-existing", "lookup-missing", "read-compatibility"}, nil},
		{"shared file", func(d *Design) { d.Tasks[0].Files = append(d.Tasks[0].Files, d.Tasks[1].Files[0]) },
			[]string{"expand", "route"}, []string{"lookup-existing", "lookup-missing", "read-compatibility"}, nil},
		{"review only", func(d *Design) { d.Rollback = "Restore a previously approved artifact." }, nil, nil, []string{"expand", "route"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, _, r := reviewExample(t)
			n.Revision = "r2"
			r.Revision = n.Revision
			r.Input = domain.Key("review input")
			tc.change(&n)
			after, _, m2 := renderExample(t, n, p, r)
			delta, err := design.Diff(m, m2, d.Review, n.Review, before.Sections(), after.Sections())
			if err != nil {
				t.Fatal(err)
			}
			impact, err := after.Impact(before, delta)
			if err != nil || !slices.Equal(impact.Replan, tc.tasks) || !slices.Equal(impact.Checks, tc.checks) || !slices.Equal(impact.Unaffected, tc.kept) || impact.Debt != nil {
				t.Fatalf("impact %+v %v", impact, err)
			}
		})
	}
}
