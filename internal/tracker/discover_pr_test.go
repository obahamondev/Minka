package tracker

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/domain"
)

func TestReadOnlyPullDiscovery(t *testing.T) {
	head, base := strings.Repeat("a", 40), strings.Repeat("b", 40)
	pr := fmt.Sprintf(`{"number":17,"state":"open","head":{"sha":"%s","repo":{"full_name":"demo/service"}},"base":{"sha":"%s","ref":"main","repo":{"full_name":"demo/service"}}}`, head, base)
	for _, tc := range []struct {
		body string
		want int
		err  error
	}{
		{pr, 17, nil}, {"", 0, domain.ErrWait}, {pr + "," + pr, 0, domain.ErrConflict},
		{strings.Replace(pr, "demo/service", "other/service", 1), 0, Denied},
		{strings.Replace(pr, "open", "closed", 1), 0, domain.ErrWait},
		{strings.Replace(pr, base, head, 1), 0, domain.ErrStale},
	} {
		c := github()
		c.Transport = transport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.Path != "/repos/demo/service/commits/"+head+"/pulls" {
				t.Fatal(r.Method, r.URL)
			}
			return reply(200, "["+tc.body+"]"), nil
		})
		got, e := c.FindPull(t.Context(), head, base, "main")
		if got != tc.want || !errors.Is(e, tc.err) {
			t.Fatal(got, e)
		}
	}
}
