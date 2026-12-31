package awstarget

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	et "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/obahamondev/Minka/internal/domain"
)

// This is the only code simulating the resource lifecycle. It is linked
// into go test alone. All SDK traffic ends inside this transport.
type registryLab struct {
	a              *rehearsal
	exists         bool
	defect         string
	reads, removed int
}

func sdkError(kind string) *http.Response {
	r := resp(fmt.Sprintf(`{"__type":%q,"message":"unavailable"}`, kind))
	r.StatusCode = 400
	return r
}
func (l *registryLab) send(req *http.Request) (*http.Response, error) {
	p := l.a.j.p
	if req.URL.Host != "api.ecr.us-east-1.amazonaws.com" || req.Method != "POST" {
		return nil, domain.ErrDenied
	}
	var q struct {
		RegistryID, RepositoryName, ResourceArn string
		RepositoryNames                         []string
		ImageIDs                                []struct{ ImageDigest, ImageTag string }
		Filter                                  struct{ ImageStatus, TagStatus string }
		AcceptedMediaTypes                      []string
		MaxResults                              int
	}
	if json.NewDecoder(req.Body).Decode(&q) != nil {
		return nil, domain.ErrInvalid
	}
	cmd := req.Header.Get("X-Amz-Target")
	cmd = cmd[strings.LastIndex(cmd, ".")+1:]
	defect := l.defect
	if cmd == "ListTagsForResource" {
		if !l.exists || q.ResourceArn != initialRepoARN {
			return nil, domain.ErrDenied
		}
		tags := p.ownership()
		if defect == "owner" {
			tags["Run"] = "unrelated"
		}
		if defect == "guard" {
			delete(tags, "GuardVersion")
		}
		var arr []map[string]string
		for k, v := range tags {
			arr = append(arr, map[string]string{"Key": k, "Value": v})
		}
		if defect == "duplicate" {
			arr = append(arr, arr[0])
		}
		b, _ := json.Marshal(arr)
		return resp(fmt.Sprintf(`{"tags":%s}`, b)), nil
	}
	if q.RegistryID != trialAccount {
		return nil, domain.ErrDenied
	}
	switch cmd {
	case "DescribeRepositories":
		l.reads++
		if len(q.RepositoryNames) != 1 || q.RepositoryNames[0] != initialRepoName {
			return nil, domain.ErrDenied
		}
		if defect == "denied" {
			return sdkError("AccessDeniedException"), nil
		}
		if !l.exists {
			return sdkError("RepositoryNotFoundException"), nil
		}
		created := p.From
		if defect == "replaced" && l.reads%2 == 0 {
			created++
		}
		if defect == "replacement" {
			created++
		}
		if defect == "adopted" {
			created--
		}
		policy := "IMMUTABLE"
		if defect == "mutable" {
			policy = "MUTABLE"
		}
		return resp(fmt.Sprintf(`{"repositories":[{"registryId":%q,"repositoryName":%q,"repositoryArn":%q,"repositoryUri":%q,"createdAt":%d,"encryptionConfiguration":{"encryptionType":"AES256"},"imageTagMutability":%q,"imageScanningConfiguration":{"scanOnPush":true}}]}`, trialAccount, initialRepoName, initialRepoARN, initialRegistry, created, policy)), nil
	case "DescribeImages":
		if !l.exists || q.RepositoryName != initialRepoName || q.MaxResults != 2 || q.Filter.TagStatus != "ANY" || q.Filter.ImageStatus != "ANY" {
			return nil, domain.ErrDenied
		}
		rows := []map[string]any{}
		if tag := l.a.x.mr.tag; tag != "" {
			names := []string{tag}
			if defect == "extra-tag" {
				names = append(names, "different")
			}
			rows = append(rows, map[string]any{"registryId": trialAccount, "repositoryName": initialRepoName, "imageTags": names, "imageDigest": p.Service.Manifest, "imageManifestMediaType": ociManifest, "imageStatus": "ACTIVE", "imagePushedAt": p.From + 3, "imageSizeInBytes": p.Service.Bytes})
		}
		if defect == "archived" {
			rows = append(rows, map[string]any{"imageStatus": "ARCHIVED", "imageDigest": domain.Key("foreign")})
		}
		if defect == "scan-finished" && len(rows) == 1 {
			rows[0]["imageScanStatus"] = map[string]string{"status": "COMPLETE"}
			rows[0]["lastRecordedPullTime"] = p.From + 50
		}
		if defect == "same-tag-new-push" && len(rows) == 1 {
			rows[0]["imagePushedAt"] = p.From + 5
		}
		data := map[string]any{"imageDetails": rows}
		if defect == "paged" {
			data["nextToken"] = "another-page"
		}
		b, _ := json.Marshal(data)
		return resp(string(b)), nil
	case "BatchGetImage":
		if !l.exists || q.RepositoryName != initialRepoName || len(q.AcceptedMediaTypes) != 1 || q.AcceptedMediaTypes[0] != ociManifest ||
			len(q.ImageIDs) != 1 || q.ImageIDs[0].ImageDigest != p.Service.Manifest || q.ImageIDs[0].ImageTag != "" || l.a.x.mr.tag == "" {
			return nil, domain.ErrDenied
		}
		manifest := string(l.a.x.mr.material.manifest)
		if defect == "changed-bytes" {
			manifest += " "
		}
		if defect == "missing-bytes" {
			return resp(`{"images":[]}`), nil
		}
		return resp(fmt.Sprintf(`{"images":[{"registryId":%q,"repositoryName":%q,"imageId":{"imageDigest":%q},"imageManifest":%q,"imageManifestMediaType":%q}]}`, trialAccount, initialRepoName, p.Service.Manifest, manifest, ociManifest)), nil
	case "BatchDeleteImage":
		if !l.exists || q.RepositoryName != initialRepoName || len(q.ImageIDs) != 1 || q.ImageIDs[0].ImageDigest != p.Service.Manifest || q.ImageIDs[0].ImageTag != "" || l.a.x.mr.tag == "" || l.removed != 0 {
			return nil, domain.ErrDenied
		}
		l.removed++
		l.a.x.mr.tag = ""
		return nil, domain.ErrUnknown // response lost after deletion
	}
	return nil, domain.ErrDenied
}

func TestFirstUseRegistryCustody(t *testing.T) {
	a := setupFirst(t, firstECR)
	lab := &registryLab{a: a}
	cl := ecr.NewFromConfig(config(lab.send))
	snapshot := func(expected string) (registryInventory, error) {
		lab.reads = 0
		return a.j.p.repoSnapshot(t.Context(), cl, expected)
	}
	witness := func(state string) {
		t.Helper()
		v, err := snapshot(state)
		if err != nil || lab.reads != 2 || !domain.Digest(v.Reads) {
			t.Fatal("snapshot", state, err)
		}
		x := a.read()
		x.Reads = v.Reads
		x.RepositoryID = v.Identity
		a.step("observe", x)
	}
	lab.defect = "denied"
	if _, err := snapshot("absent"); err == nil {
		t.Fatal("access denial became absence")
	}
	lab.defect = ""
	if _, err := snapshot("absent"); err != nil {
		t.Fatal("initial", err)
	}
	a.advance() // Independent guard acknowledged before the registry.
	a.reserve()
	lab.exists = true
	for _, d := range []string{"owner", "guard", "duplicate", "replaced", "adopted", "mutable", "archived", "paged"} {
		lab.defect = d
		if _, err := snapshot("empty"); err == nil {
			t.Fatal("accepted", d)
		}
	}
	lab.defect = ""
	witness("empty")
	a.reserve()
	if _, e := a.upload(); e != nil {
		t.Fatal("publish", e)
	}
	for _, d := range []string{"extra-tag", "archived", "paged"} {
		lab.defect = d
		if _, e := snapshot("sole"); e == nil {
			t.Fatal("wrong digest scope", d)
		}
	}
	lab.defect = ""
	witness("sole")
	if a.s.Next != "drop-digest" {
		t.Fatal("ECS entered registry trial")
	}
	a.reserve()
	if _, e := snapshot("sole"); e != nil {
		t.Fatal("cleanup refused", e)
	}
	if a.s.Pending == "" || !a.s.Guard {
		t.Fatal("unowned")
	}
	_, err := cl.BatchDeleteImage(t.Context(), &ecr.BatchDeleteImageInput{RegistryId: aws.String(trialAccount), RepositoryName: aws.String(initialRepoName), ImageIds: []et.ImageIdentifier{{ImageDigest: aws.String(a.j.p.Service.Manifest)}}}, singleRequest)
	if !errors.Is(err, domain.ErrUnknown) || lab.removed != 1 {
		t.Fatal("uncertainty", err)
	}
	a.resume()
	a.reject("reserve", firstEvidence{})
	witness("empty")
	a.reserve()
	if _, e := snapshot("empty"); e != nil {
		t.Fatal("nonempty repository")
	}
	lab.exists = false // simulated CFN non-force removal, no DeleteRepository call
	witness("absent")
	a.until("")
	if a.s.Result != "rehearsal-clean" || lab.removed != 1 {
		t.Fatal("failure", a.s.Result)
	}
	a.emit("ecr-digest-removal")
	t.Log("ECR_ONLY synthetic: typed absence, two reads including archived images, isolated source, deletion by digest, lost acknowledgement reconciled after restart, no forced or repeated delete")
}
