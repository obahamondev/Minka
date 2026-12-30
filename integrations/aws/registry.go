package awstarget

import (
	"context"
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

func (r Registry) Lookup(ctx context.Context, key string) (release.Artifact, error) {
	if e := r.validate(key); e != nil {
		return release.Artifact{}, e
	}
	if err := r.immutable(ctx); err != nil {
		return release.Artifact{}, err
	}
	tag := "minka-" + key[7:]
	result, e := r.Client.DescribeImages(ctx, &ecr.DescribeImagesInput{RepositoryName: &r.Repository, RegistryId: &r.Account, ImageIds: []et.ImageIdentifier{{ImageTag: &tag}}})
	if e != nil || len(result.ImageDetails) != 1 || aws.ToString(result.NextToken) != "" {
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
	return r.Expected, nil
}

func (r Registry) Publish(ctx context.Context, a release.Artifact, key string) (string, error) {
	if e := r.validate(key); e != nil {
		return "", e
	}
	if domain.Key(a) != domain.Key(r.Expected) {
		return "", domain.ErrDenied
	}
	if err := r.immutable(ctx); err != nil {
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
