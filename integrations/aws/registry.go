package awstarget

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	et "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// Registry attaches an immutable release tag to an OCI manifest whose
// layers have already been uploaded by a protected builder. One instance
// binds one approved release. The journal owns retries and reconciliation.
type Registry struct {
	Client                                                      *ecr.Client
	Account, Repository, URI, Operation, FinalSHA, BuildProfile string
	Required                                                    []string
	Expected                                                    release.Artifact
	Manifest                                                    []byte
	Fence                                                       *WriteReview
}

var _ release.Registry = Registry{}

var (
	accountID = regexp.MustCompile("^[0-9]{12}$")
	regionID  = regexp.MustCompile("^[a-z]{2}-[a-z]+-[0-9]+$")
	repoPath  = regexp.MustCompile("^[a-z0-9]+([._/-][a-z0-9]+)*$")
)

// The SDK client, release profile and immutable reference must address
// exactly the same commercial AWS registry. Tags never identify an image.
func ecrRepository(account, region, uri string) (string, bool) {
	host, repo, found := strings.Cut(uri, "/")
	return repo, found && accountID.MatchString(account) && regionID.MatchString(region) &&
		host == account+".dkr.ecr."+region+".amazonaws.com" &&
		len(repo) >= 2 && len(repo) <= 256 && repoPath.MatchString(repo)
}

const ociManifest = "application/vnd.oci.image.manifest.v1+json"
const ociConfig = "application/vnd.oci.image.config.v1+json"

// Only the single-image OCI profile is handled here. No nested indexes,
// detached artifacts, external layer URLs or alternate media types. The
// authenticated build evidence must separately cover platform and purpose.
func singleImage(raw []byte) bool {
	type descriptor struct {
		Media  string `json:"mediaType"`
		Digest string `json:"digest"`
		Size   int64  `json:"size"`
	}
	var doc struct {
		Schema int          `json:"schemaVersion"`
		Media  string       `json:"mediaType"`
		Config descriptor   `json:"config"`
		Layers []descriptor `json:"layers"`
	}
	if len(raw) > 2<<20 || domain.Strict(raw, &doc) != nil || doc.Schema != 2 || doc.Media != ociManifest ||
		doc.Config.Media != ociConfig || doc.Config.Size <= 0 || !domain.Digest(doc.Config.Digest) ||
		len(doc.Layers) == 0 {
		return false
	}
	for _, layer := range doc.Layers {
		switch layer.Media {
		case "application/vnd.oci.image.layer.v1.tar", "application/vnd.oci.image.layer.v1.tar+gzip", "application/vnd.oci.image.layer.v1.tar+zstd":
		default:
			return false
		}
		if layer.Size <= 0 || !domain.Digest(layer.Digest) || layer.Digest == doc.Config.Digest {
			return false
		}
	}
	return true
}

func (r Registry) validate(key string) error {
	if r.Client == nil || !domain.Digest(key) || r.Operation != key ||
		r.Expected.RegistryRef != r.URI+"@"+r.Expected.Digest || r.Expected.Type != "oci" ||
		!singleImage(r.Manifest) || domain.Hash(r.Manifest) != r.Expected.Digest {
		return domain.ErrDenied
	}
	if name, ok := ecrRepository(r.Account, r.Client.Options().Region, r.URI); !ok || name != r.Repository {
		return domain.ErrDenied
	}
	return r.Expected.Validate(r.FinalSHA, r.BuildProfile, r.Required)
}

func (r Registry) immutable(ctx context.Context) error {
	out, err := r.Client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RegistryId: &r.Account, RepositoryNames: []string{r.Repository}})
	if err != nil || len(out.Repositories) != 1 || aws.ToString(out.NextToken) != "" {
		return domain.ErrUnknown
	}
	repo := out.Repositories[0]
	if repo.ImageTagMutability != et.ImageTagMutabilityImmutable || len(repo.ImageTagMutabilityExclusionFilters) != 0 ||
		aws.ToString(repo.RegistryId) != r.Account || aws.ToString(repo.RepositoryName) != r.Repository || aws.ToString(repo.RepositoryUri) != r.URI {
		return domain.ErrDenied
	}
	return nil
}

// Only ECR's typed missing-tag result permits a first write. Access denial,
// incomplete reads and a different digest are never interpreted as absence.
var errNoTag = errors.New("unassigned operation tag")

func (r Registry) Lookup(ctx context.Context, key string) (release.Artifact, error) {
	a, err := r.read(ctx, key)
	if errors.Is(err, errNoTag) {
		return release.Artifact{}, domain.ErrUnknown
	}
	return a, err
}

func (r Registry) read(ctx context.Context, key string) (release.Artifact, error) {
	if e := r.validate(key); e != nil {
		return release.Artifact{}, e
	}
	if err := r.immutable(ctx); err != nil {
		return release.Artifact{}, err
	}
	tag := "minka-" + key[7:]
	result, e := r.Client.DescribeImages(ctx, &ecr.DescribeImagesInput{RepositoryName: &r.Repository, RegistryId: &r.Account, ImageIds: []et.ImageIdentifier{{ImageTag: &tag}}})
	var missing *et.ImageNotFoundException
	if errors.As(e, &missing) {
		return release.Artifact{}, errNoTag
	}
	if e != nil || result == nil || len(result.ImageDetails) != 1 || aws.ToString(result.NextToken) != "" {
		return release.Artifact{}, domain.ErrUnknown
	}
	img := result.ImageDetails[0]
	if aws.ToString(img.RegistryId) != r.Account || aws.ToString(img.RepositoryName) != r.Repository ||
		!slices.Contains(img.ImageTags, tag) || aws.ToString(img.ImageDigest) != r.Expected.Digest {
		return release.Artifact{}, domain.ErrStale
	}
	if aws.ToString(img.ImageManifestMediaType) != ociManifest ||
		(img.ArtifactMediaType != nil && *img.ArtifactMediaType != ociConfig) {
		return release.Artifact{}, domain.ErrStale
	}
	if img.ImageStatus != et.ImageStatusActive {
		return release.Artifact{}, domain.ErrUnknown
	}
	// Read the actual manifest by digest. A tag or the PutImage response
	// alone does not prove the single-image OCI bytes survived the push.
	got, err := r.Client.BatchGetImage(ctx, &ecr.BatchGetImageInput{
		RegistryId: &r.Account, RepositoryName: &r.Repository,
		ImageIds:           []et.ImageIdentifier{{ImageDigest: &r.Expected.Digest}},
		AcceptedMediaTypes: []string{ociManifest},
	})
	if err != nil || got == nil || len(got.Failures) != 0 || len(got.Images) != 1 {
		return release.Artifact{}, domain.ErrUnknown
	}
	im := got.Images[0]
	if im.ImageId == nil || aws.ToString(im.ImageId.ImageDigest) != r.Expected.Digest ||
		aws.ToString(im.RepositoryName) != r.Repository || aws.ToString(im.RegistryId) != r.Account ||
		aws.ToString(im.ImageManifestMediaType) != ociManifest ||
		aws.ToString(im.ImageManifest) != string(r.Manifest) {
		return release.Artifact{}, domain.ErrStale
	}
	return r.Expected, nil
}

// PlanPublish requires actual typed absence. An existing, verified operation
// has nothing left to submit, even after an ambiguous SDK response.
func (r Registry) PlanPublish(ctx context.Context, key string) (*WriteIntent, error) {
	_, err := r.read(ctx, key)
	if err == nil {
		return nil, nil
	}
	if !errors.Is(err, errNoTag) {
		return nil, err
	}
	i := r.intent()
	return &i, nil
}

func (r Registry) Publish(ctx context.Context, a release.Artifact, key string) (string, error) {
	if e := r.validate(key); e != nil {
		return "", e
	}
	if domain.Key(a) != domain.Key(r.Expected) {
		return "", domain.ErrDenied
	}
	intent, err := r.PlanPublish(ctx, key)
	if err != nil {
		return "", err
	}
	if intent == nil {
		return r.Expected.RegistryRef, nil
	}
	if err := r.Fence.consume(ctx, *intent, nil); err != nil {
		return "", err
	}
	// An accepted request and a lost response require the same readback.
	// Only the operation journal may decide what to do after uncertainty.
	_, _ = r.Client.PutImage(ctx, &ecr.PutImageInput{
		RepositoryName: &r.Repository, RegistryId: &r.Account, ImageManifest: aws.String(string(r.Manifest)),
		ImageDigest: &a.Digest, ImageManifestMediaType: aws.String(ociManifest), ImageTag: aws.String("minka-" + key[7:]),
	}, func(o *ecr.Options) { o.RetryMaxAttempts = 1 })
	if _, err := r.Lookup(ctx, key); err != nil {
		return "", domain.ErrUnknown
	}
	return a.RegistryRef, nil
}
