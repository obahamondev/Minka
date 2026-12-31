package console

import (
	"encoding/json"
	"github.com/obahamondev/Minka/internal/domain"
	"maps"
	"strings"
	"testing"
	"time"
)

func TestManualReviewPreview(t *testing.T) {
	a := setup(t)
	author := a.person("proposer", true)
	reviewer := a.person("reviewer", false)
	w, p, base := author.project()
	cfg, draft, d := example(t)
	path := author.publish(base, cfg, draft)
	info := author.call(200, path, nil)
	d.Project = p
	data, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	input := object{"origin": "manual", "revision": 1, "revision_digest": info["ticket"].(object)["revision_digest"], "policy_digest": info["plan"].(object)["digest"], "design_json": string(data)}
	endpoint := path + "/designs"
	preview := endpoint + "/preview"
	reviewer.call(404, preview, input)
	author.grant(w, p, "admin", 0, reviewer)
	reviewer.call(403, preview, input)
	author.call(403, endpoint, input)
	bad := maps.Clone(input)
	bad["design_json"] = strings.Replace(string(data), "{", `{"PROJECT":"shadow",`, 1)
	author.call(400, preview, bad)
	bad["design_json"] = strings.Replace(string(data), "{", `{"extra":true,`, 1)
	author.call(400, preview, bad)
	bad = maps.Clone(input)
	bad["design"] = d
	author.call(400, preview, bad)
	first := author.call(200, preview, input)
	if first["execution_authorized"] != false || first["files"] != float64(10) || first["origin"] != "manual" || !domain.Digest(first["manifest_digest"].(string)) || first["links"] != nil {
		t.Fatal("unbound manual preview")
	}
	confirm := maps.Clone(input)
	confirm["manifest_digest"] = first["manifest_digest"]
	confirm["preview_digest"] = first["preview_digest"]
	author.call(403, endpoint, confirm)
	confirm["accepted"] = true
	reviewer.call(403, endpoint, confirm)
	changed := maps.Clone(confirm)
	changed["design_json"] = string(data) + "\n"
	author.call(409, endpoint, changed)
	changed = maps.Clone(confirm)
	changed["manifest_digest"] = domain.Key("other")
	author.call(409, endpoint, changed)
	if author.call(200, path, nil)["review"] != nil || len(author.call(200, base+"/inbox", nil)["requests"].([]any)) != 0 {
		t.Fatal("preview became a review")
	}
	author.grant(w, p, "remove", 1, reviewer)
	author.call(409, endpoint, confirm)
	again := author.call(200, preview, input)
	confirm["preview_digest"] = again["preview_digest"]
	expired := a.s.now().Add(time.Duration(previewLifetime) * time.Second)
	a.s.now = func() time.Time { return expired }
	author.call(409, endpoint, confirm)
	last := author.call(200, preview, input)
	confirm["preview_digest"] = last["preview_digest"]
	created := author.call(200, endpoint, confirm, "bind-review")
	replay := author.call(200, endpoint, confirm, "bind-review")
	if created["id"] != replay["id"] || created["status"] != "pending" || created["proposal"].(object)["manifest_digest"] != first["manifest_digest"] || len(author.call(200, base+"/inbox", nil)["requests"].([]any)) != 1 {
		t.Fatal("wrong design, duplicate or automatic decision")
	}
	author.call(409, preview, input)
}
