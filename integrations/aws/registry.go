package awstarget

import (
	"context"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	et "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
	"strings"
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

func (r Registry) validate(key string) error {
	if r.Client == nil || !domain.Digest(key) || r.Operation != key || !strings.HasPrefix(r.URI, r.Account+".dkr.ecr.") || !strings.HasSuffix(r.URI, "/"+r.Repository) || r.Expected.RegistryRef != r.URI+"@"+r.Expected.Digest || r.Expected.Type != "oci" {
		return domain.ErrDenied
	}
	return r.Expected.Validate(r.FinalSHA, r.BuildProfile, r.Required)
}
func (r Registry) Lookup(ctx context.Context, key string) (release.Artifact, error) {
	if e := r.validate(key); e != nil {
		return release.Artifact{}, e
	}
	result, e := r.Client.DescribeImages(ctx, &ecr.DescribeImagesInput{RepositoryName: &r.Repository, RegistryId: &r.Account, ImageIds: []et.ImageIdentifier{{ImageTag: aws.String("minka-" + key[7:])}}})
	if e != nil || len(result.ImageDetails) != 1 {
		return release.Artifact{}, domain.ErrUnknown
	}
	if aws.ToString(result.ImageDetails[0].ImageDigest) != r.Expected.Digest {
		return release.Artifact{}, domain.ErrStale
	}
	return r.Expected, nil
}
func (r Registry) Publish(ctx context.Context, a release.Artifact, key string) (string, error) {
	if e := r.validate(key); e != nil {
		return "", e
	}
	if domain.Key(a) != domain.Key(r.Expected) || domain.Hash(r.Manifest) != a.Digest {
		return "", domain.ErrDenied
	}
	repo, e := r.Client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RegistryId: &r.Account, RepositoryNames: []string{r.Repository}})
	if e != nil || len(repo.Repositories) != 1 || repo.Repositories[0].ImageTagMutability != et.ImageTagMutabilityImmutable || aws.ToString(repo.Repositories[0].RepositoryUri) != r.URI {
		return "", domain.ErrDenied
	}
	_, e = r.Client.PutImage(ctx, &ecr.PutImageInput{RepositoryName: &r.Repository, RegistryId: &r.Account, ImageManifest: aws.String(string(r.Manifest)), ImageDigest: &a.Digest, ImageTag: aws.String("minka-" + key[7:])})
	if e != nil {
		if _, inspect := r.Lookup(ctx, key); inspect != nil {
			return "", domain.ErrUnknown
		}
	}
	return a.RegistryRef, nil
}
