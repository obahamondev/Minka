// Package awstarget is optional. There are no implicit SDK credentials,
// region discovery, background agents or startup calls.
package awstarget

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cw "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/obahamondev/Minka/internal/artifacts"
	"github.com/obahamondev/Minka/internal/domain"
	"io"
	"regexp"
	"strings"
	"time"
)

// Identity requires a provider-specific OIDC token source and an explicit
// role. STS evaluates the trust policy, including repository and environment.
func Identity(region, role string, source stscreds.IdentityTokenRetriever) (aws.Config, error) {
	if source == nil || !regexp.MustCompile("^arn:aws:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$").MatchString(role) || !regexp.MustCompile("^[a-z]{2}-[a-z]+-[0-9]+$").MatchString(region) {
		return aws.Config{}, domain.ErrDenied
	}
	cfg := aws.Config{Region: region, RetryMaxAttempts: 1, Credentials: aws.AnonymousCredentials{}}
	provider := stscreds.NewWebIdentityRoleProvider(sts.NewFromConfig(cfg), role, source, func(o *stscreds.WebIdentityRoleOptions) { o.Duration = 15 * time.Minute; o.RoleSessionName = "minka" })
	cfg.Credentials = aws.NewCredentialsCache(provider)
	return cfg, nil
}

type SecretRef struct{ ARN, Version string }
type Vault struct {
	Client *secretsmanager.Client
	// Indexed by binding and operation, never resolved by model output.
	Refs map[[2]string]SecretRef
}

func (v Vault) Resolve(ctx context.Context, binding, purpose string) ([]byte, error) {
	ref, ok := v.Refs[[2]string{binding, purpose}]
	if v.Client == nil || !ok || !strings.HasPrefix(ref.ARN, "arn:aws:secretsmanager:") || ref.Version == "" {
		return nil, domain.ErrDenied
	}
	resp, e := v.Client.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: &ref.ARN, VersionId: &ref.Version})
	if e != nil || resp.SecretString == nil || aws.ToString(resp.VersionId) != ref.Version || aws.ToString(resp.ARN) != ref.ARN {
		return nil, domain.ErrDenied
	}
	return []byte(*resp.SecretString), nil
}

type Bucket struct {
	Client               *s3.Client
	Name, Owner, Project string
}

var _ artifacts.Store = Bucket{}

func (b Bucket) key(hash string) (string, error) {
	if b.Client == nil || !domain.Digest(hash) || !regexp.MustCompile("^[0-9]{12}$").MatchString(b.Owner) || !regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$").MatchString(b.Project) || b.Name == "" {
		return "", domain.ErrDenied
	}
	return b.Project + "/sha256/" + hash[7:], nil
}
func (b Bucket) Get(ctx context.Context, digest string) ([]byte, error) {
	key, e := b.key(digest)
	if e != nil {
		return nil, e
	}
	out, e := b.Client.GetObject(ctx, &s3.GetObjectInput{Bucket: &b.Name, ExpectedBucketOwner: &b.Owner, Key: &key})
	if e != nil {
		return nil, domain.ErrUnknown
	}
	defer out.Body.Close()
	data, e := io.ReadAll(io.LimitReader(out.Body, artifacts.MaxSize+1))
	if e != nil || len(data) > artifacts.MaxSize || domain.Hash(data) != digest {
		return nil, domain.ErrCorrupt
	}
	return data, nil
}
func (b Bucket) Put(ctx context.Context, data []byte) (string, error) {
	if len(data) > artifacts.MaxSize {
		return "", domain.ErrInvalid
	}
	digest := domain.Hash(data)
	key, e := b.key(digest)
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(data)
	_, e = b.Client.PutObject(ctx, &s3.PutObjectInput{Bucket: &b.Name, ExpectedBucketOwner: &b.Owner, Key: &key, Body: bytes.NewReader(data), IfNoneMatch: aws.String("*"), ChecksumSHA256: aws.String(base64.StdEncoding.EncodeToString(sum[:]))})
	if e != nil {
		if _, check := b.Get(ctx, digest); check != nil {
			return "", domain.ErrUnknown
		}
	}
	return digest, nil
}

type Metrics struct {
	Client  *cloudwatch.Client
	Project string
}

func (m Metrics) Record(ctx context.Context, run string, u domain.Usage) error {
	if m.Client == nil || !domain.ID(m.Project) || !domain.Digest(run) {
		return domain.ErrDenied
	}
	values := map[string]int64{"ProviderTurns": int64(u.Turns), "Reworks": int64(u.Rework), "Attempts": int64(u.Attempts)}
	if u.Tokens != nil && !u.Unknown {
		values["MeasuredTokens"] = *u.Tokens
	}
	if u.SpentMicros > 0 {
		values["RecordedCostMicros"] = u.SpentMicros
	}
	points := []cw.MetricDatum{}
	for k, v := range values {
		points = append(points, cw.MetricDatum{MetricName: aws.String(k), Value: aws.Float64(float64(v)), Dimensions: []cw.Dimension{{Name: aws.String("Project"), Value: &m.Project}, {Name: aws.String("Run"), Value: &run}}})
	}
	_, e := m.Client.PutMetricData(ctx, &cloudwatch.PutMetricDataInput{Namespace: aws.String("Minka"), MetricData: points})
	if e != nil {
		return domain.ErrUnknown
	}
	return nil
}
