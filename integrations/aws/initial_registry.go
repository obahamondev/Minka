package awstarget

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecr"
	et "github.com/aws/aws-sdk-go-v2/service/ecr/types"
	"github.com/obahamondev/Minka/internal/domain"
)

const initialRepoName = "minka-test-service"
const initialRepoARN = "arn:aws:ecr:us-east-1:" + trialAccount + ":repository/" + initialRepoName

// In the rehearsal both the account and version are fixed to the laboratory.
// No real account or role can be selected by passing a plan from the CLI.
func (p initialPlan) ownership() map[string]string {
	guard := "arn:aws:lambda:us-east-1:" + trialAccount + ":function:minka-test-stop:1"
	if p.Mode == firstECR {
		guard = registryExpiryFunction
	}
	return map[string]string{
		"Application": "minka", "Owner": "minka-test", "Purpose": "service", "Environment": "review", "Review": "disabled",
		"Run": p.subject()[7:39], "Ticket": p.Ticket, "Design": p.Design, "Candidate": p.Service.Candidate,
		"GuardVersion": guard,
		"ExpiresUTC":   time.Unix(p.StopBy, 0).UTC().Format(time.RFC3339),
	}
}

type registryInventory struct {
	Identity string
	Reads    string
}

func (p initialPlan) registryIdentity(created time.Time) string {
	return domain.Key("minka.first.repo-instance.v1", p.subject(), initialRepoARN, p.ownership(), created.UnixNano())
}

// Inspect only the pinned, dedicated resource. Lack of visibility is not
// absence. ImageStatus defaults to ACTIVE in ECR, which could hide another
// image. Explicitly include archived, activating and untagged images.
func (p initialPlan) repoSnapshot(ctx context.Context, client *ecr.Client, expected string) (registryInventory, error) {
	var none registryInventory
	var instance string
	if p.Account != trialAccount || p.Region != initialRegion || p.Publication.Registry != initialRegistry ||
		p.Service.Manifest == LabManifest || p.Service.Archive == LabArchive || !domain.Digest(p.Publication.Operation) || client == nil {
		return none, domain.ErrDenied
	}
	conf := client.Options()
	if conf.Region != initialRegion || conf.BaseEndpoint != nil || conf.EndpointResolver != nil {
		return none, domain.ErrDenied
	}
	switch expected {
	case "absent", "empty", "sole":
	default:
		return none, domain.ErrDenied
	}
	fetch := func() (string, error) {
		d, e := client.DescribeRepositories(ctx, &ecr.DescribeRepositoriesInput{RegistryId: aws.String(p.Account), RepositoryNames: []string{initialRepoName}}, singleRequest)
		var missing *et.RepositoryNotFoundException
		if errors.As(e, &missing) && expected == "absent" {
			return domain.Key(p.subject(), initialRepoARN, expected), nil
		}
		if e != nil || d == nil || len(d.Repositories) != 1 || aws.ToString(d.NextToken) != "" {
			return "", domain.ErrUnknown
		}
		r := d.Repositories[0]
		if expected == "absent" || r.CreatedAt == nil || r.CreatedAt.Unix() < p.From || r.CreatedAt.Unix() >= p.Until ||
			aws.ToString(r.RegistryId) != p.Account || aws.ToString(r.RepositoryName) != initialRepoName ||
			aws.ToString(r.RepositoryArn) != initialRepoARN || aws.ToString(r.RepositoryUri) != initialRegistry ||
			r.ImageTagMutability != et.ImageTagMutabilityImmutable || len(r.ImageTagMutabilityExclusionFilters) != 0 ||
			r.EncryptionConfiguration == nil || r.EncryptionConfiguration.EncryptionType != et.EncryptionTypeAes256 ||
			r.EncryptionConfiguration.KmsKey != nil || r.ImageScanningConfiguration == nil || !r.ImageScanningConfiguration.ScanOnPush {
			return "", domain.ErrDenied
		}
		labels, e := client.ListTagsForResource(ctx, &ecr.ListTagsForResourceInput{ResourceArn: aws.String(initialRepoARN)}, singleRequest)
		if e != nil || labels == nil {
			return "", domain.ErrUnknown
		}
		instance = p.registryIdentity(*r.CreatedAt)
		tags := map[string]string{}
		for _, v := range labels.Tags {
			k := aws.ToString(v.Key)
			if _, ok := tags[k]; ok || k == "" || aws.ToString(v.Value) == "" {
				return "", domain.ErrDenied
			}
			tags[k] = *v.Value
		}
		if !maps.Equal(tags, p.ownership()) {
			return "", domain.ErrDenied
		}
		images, e := client.DescribeImages(ctx, &ecr.DescribeImagesInput{RegistryId: aws.String(p.Account), RepositoryName: aws.String(initialRepoName),
			Filter: &et.DescribeImagesFilter{ImageStatus: et.ImageStatusFilterAny, TagStatus: et.TagStatusAny}, MaxResults: aws.Int32(2)}, singleRequest)
		if e != nil || images == nil || aws.ToString(images.NextToken) != "" {
			return "", domain.ErrUnknown
		}
		var immutableImage string
		if expected == "empty" {
			if len(images.ImageDetails) != 0 {
				return "", domain.ErrConflict
			}
		} else {
			if len(images.ImageDetails) != 1 {
				return "", domain.ErrConflict
			}
			i := images.ImageDetails[0]
			if i.ImageStatus != et.ImageStatusActive || aws.ToString(i.ImageDigest) != p.Service.Manifest ||
				aws.ToString(i.RepositoryName) != initialRepoName || aws.ToString(i.RegistryId) != p.Account ||
				!slices.Equal(i.ImageTags, []string{"minka-" + p.Publication.Operation[7:]}) ||
				aws.ToString(i.ImageManifestMediaType) != ociManifest || i.ImagePushedAt == nil || i.ImagePushedAt.Before(*r.CreatedAt) ||
				(i.ArtifactMediaType != nil && aws.ToString(i.ArtifactMediaType) != ociConfig) || i.ImagePushedAt.Unix() >= p.Until || i.ImageSizeInBytes == nil || *i.ImageSizeInBytes <= 0 || *i.ImageSizeInBytes > 8<<20 {
				return "", domain.ErrDenied
			}

			// DescribeImages is an inventory, not a proof of manifest bytes. Read the
			// original OCI body by digest on each pass. Do not key ownership on
			// asynchronous scan / last-pull metadata, which can change by itself.
			bundle, err := client.BatchGetImage(ctx, &ecr.BatchGetImageInput{RegistryId: aws.String(p.Account), RepositoryName: aws.String(initialRepoName),
				ImageIds: []et.ImageIdentifier{{ImageDigest: aws.String(p.Service.Manifest)}}, AcceptedMediaTypes: []string{ociManifest}}, singleRequest)
			if err != nil || bundle == nil || len(bundle.Failures) != 0 || len(bundle.Images) != 1 {
				return "", domain.ErrUnknown
			}
			m := bundle.Images[0]
			manifest := []byte(aws.ToString(m.ImageManifest))
			if aws.ToString(m.RegistryId) != p.Account || aws.ToString(m.RepositoryName) != initialRepoName || m.ImageId == nil ||
				aws.ToString(m.ImageId.ImageDigest) != p.Service.Manifest || (m.ImageId.ImageTag != nil && aws.ToString(m.ImageId.ImageTag) != i.ImageTags[0]) ||
				aws.ToString(m.ImageManifestMediaType) != ociManifest || !singleImage(manifest) || domain.Hash(manifest) != p.Service.Manifest {
				return "", domain.ErrStale
			}
			immutableImage = domain.Key("minka.first.manifest.v1", p.Service.Manifest, i.ImagePushedAt.UnixNano(), *i.ImageSizeInBytes, i.ImageStatus, i.ImageTags, ociManifest)
		}
		return domain.Key("minka.first.inventory.v2", instance, expected, immutableImage), nil
	}
	first, e := fetch()
	if e != nil {
		return none, e
	}
	second, e := fetch()
	if e != nil {
		return none, e
	}
	if second != first {
		return none, domain.ErrStale
	}
	return registryInventory{Identity: instance, Reads: domain.Key("minka.first.two-reads.v1", first, second)}, nil
}
