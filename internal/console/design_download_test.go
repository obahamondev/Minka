package console

import (
	"bytes"
	"strings"
	"testing"

	"github.com/obahamondev/Minka/internal/design"
	"github.com/obahamondev/Minka/internal/domain"
)

func TestScopedDesignDownload(t *testing.T) {
	a := setup(t)
	u := a.person("author", true)
	v := a.person("reader", false)
	w, p, base := u.project()
	cfg, draft, d := example(t)
	ticket := u.publish(base, cfg, draft)
	info := u.call(200, ticket, nil)
	d.Project = p
	current := object{"origin": "manual", "revision": 1, "revision_digest": info["ticket"].(object)["revision_digest"], "policy_digest": info["plan"].(object)["digest"], "design": d}
	links := u.call(200, ticket+"/designs", current)["proposal"].(object)["links"].(object)
	digest := links["manifest"].(string)
	address := strings.TrimSuffix(links["reader"].(string), "review.html") + design.Download
	v.call(404, address, nil)
	u.grant(w, p, "viewer", 0, v)
	resp := v.request("GET", address, nil, "")
	data := resp.Body.Bytes()
	headers := resp.Header()
	if resp.Code != 200 || headers.Get("Content-Type") != "application/zip" || headers.Get("Content-Disposition") != "attachment; filename=\"review.zip\"" || headers.Get("X-Minka-Manifest") != digest || headers.Get("X-Minka-Digest") != domain.Hash(data) {
		t.Fatal("unbound archive response", resp.Code)
	}
	if copy := u.request("GET", address, nil, ""); !bytes.Equal(copy.Body.Bytes(), data) {
		t.Fatal("unstable archive")
	}
	got, e := design.VerifyArchive(bytes.NewReader(data), digest)
	if e != nil || got.Scope.Project != p || got.Scope.Workspace != w || got.Scope.Revision != "r1" || len(got.Files) != 10 || got.Digest() != digest {
		t.Fatal("invalid downloaded design", e)
	}
	if _, e = design.VerifyArchive(bytes.NewReader(data), domain.Key("wrong")); e == nil {
		t.Fatal("wrong manifest accepted")
	}
	changed := bytes.Clone(data)
	changed[len(changed)/2] ^= 1
	for _, raw := range [][]byte{changed, data[:len(data)-1], append(bytes.Clone(data), 'x'), append([]byte{0}, data...)} {
		if _, e = design.VerifyArchive(bytes.NewReader(raw), digest); e == nil {
			t.Fatal("archive mutation accepted")
		}
	}
	u.grant(w, p, "remove", 1, v)
	v.call(404, address, nil)
}
