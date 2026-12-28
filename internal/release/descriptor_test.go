package release

import (
	"context"
	"fmt"
	"github.com/obahamondev/Minka/internal/domain"
	"testing"
)

func TestDescriptorRequiresTrust(t *testing.T) {
	h := domain.Key("profile")
	sbom := []byte("sbom")
	proof := []byte("bundle")
	raw := []byte(fmt.Sprintf(`{"type":"oci","digest":%q,"source_sha":%q,"build_run_id":"10","registry_ref":%q,"build_profile_hash":%q,"sbom_ref":%q,"provenance_ref":%q,"security_scan":"passed","required_checks":[{"id":"final-checks","sha":%q,"status":"passed"}]}`, h, sha, "registry@"+h, h, domain.Hash(sbom), domain.Hash(proof), sha))
	checks := []Check{{"final-checks", sha, "passed", h, 1}}
	test := func(v ProvenanceVerifier) error {
		_, e := Import(t.Context(), raw, proof, sbom, "10", sha, h, "registry", checks, v)
		return e
	}
	if test(nil) == nil {
		t.Fatal("missing verification")
	}
	verified := func(context.Context, Descriptor, []byte) error { return nil }
	if e := test(verified); e != nil {
		t.Fatal(e)
	}
	proof = []byte("changed")
	if test(verified) == nil {
		t.Fatal("tampered evidence")
	}
}
