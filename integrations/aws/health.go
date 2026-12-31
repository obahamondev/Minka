package awstarget

import (
	"context"
	"regexp"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/cloudwatch"
	cw "github.com/aws/aws-sdk-go-v2/service/cloudwatch/types"
	"github.com/obahamondev/Minka/internal/domain"
	"github.com/obahamondev/Minka/internal/release"
)

// Health observes a signal written by the independent service monitor.
// The deployment process and application must not have permission to emit it.
type Health struct {
	Client                   *cloudwatch.Client
	Account, Region, Project string
}
type statistics interface {
	GetMetricStatistics(context.Context, *cloudwatch.GetMetricStatisticsInput, ...func(*cloudwatch.Options)) (*cloudwatch.GetMetricStatisticsOutput, error)
}

var _ statistics = (*cloudwatch.Client)(nil)

func (m Health) Observe(ctx context.Context, b release.Binding, r release.Receipt) (release.Observation, error) {
	if m.Client == nil || m.Client.Options().Region != m.Region {
		return release.Observation{}, domain.ErrDenied
	}
	return m.read(ctx, b, r, m.Client, time.Now())
}

// Query the last complete UTC minutes, once. A gap schedules a later
// inspection. A signal from another release cannot fill that gap.
func (m Health) read(ctx context.Context, b release.Binding, r release.Receipt, client statistics, now time.Time) (release.Observation, error) {
	var empty release.Observation
	p := b.Plan.Profile
	if !b.Valid() || r.ID != b.Key() || !r.Match(b.Plan) || r.Revision != b.Revision || b.Destination.Account != m.Account || b.Destination.Region != m.Region || p.Project != m.Project || !regexp.MustCompile("^[0-9]{12}$").MatchString(m.Account) || p.Target != "ecs-fargate" && p.Target != "lambda" {
		return empty, domain.ErrDenied
	}
	minutes := (p.ObservationSeconds + 59) / 60
	end := now.UTC().Truncate(time.Minute)
	start := end.Add(-time.Duration(minutes) * time.Minute)
	if start.Unix() < r.At || now.Unix()-end.Unix() > p.EvidenceAgeSeconds {
		return empty, domain.ErrWait
	}
	req := &cloudwatch.GetMetricStatisticsInput{
		Namespace: aws.String("Minka/Delivery"), MetricName: aws.String("Healthy"),
		Dimensions: []cw.Dimension{
			{Name: aws.String("Project"), Value: aws.String(m.Project)},
			{Name: aws.String("Environment"), Value: aws.String(r.Environment)},
			{Name: aws.String("Deployment"), Value: aws.String(r.ID)},
		},
		StartTime: &start, EndTime: &end, Period: aws.Int32(60), Statistics: []cw.Statistic{cw.StatisticMinimum},
	}
	data, e := client.GetMetricStatistics(ctx, req)
	if e != nil || data == nil {
		return empty, domain.ErrUnknown
	}
	if int64(len(data.Datapoints)) != minutes {
		return empty, domain.ErrWait
	}
	samples := make([]int, minutes)
	healthy := true
	for _, point := range data.Datapoints {
		if point.Timestamp == nil || point.Minimum == nil || point.Timestamp.Nanosecond() != 0 || point.Timestamp.Unix()%60 != 0 || *point.Minimum != 1 && *point.Minimum != 0 {
			return empty, domain.ErrCorrupt
		}
		at := (point.Timestamp.Unix() - start.Unix()) / 60
		if at < 0 || at >= minutes || samples[at] != 0 {
			return empty, domain.ErrCorrupt
		}
		samples[at] = 1
		if *point.Minimum == 0 {
			samples[at] = -1
			healthy = false
		}
	}
	proof := domain.Key("cloudwatch-minimum-v1", m.Account, m.Region, m.Project, r.ID, start.Unix(), end.Unix(), samples)
	return release.Observation{Subject: domain.Key(r), Proof: proof, Start: start.Unix(), End: end.Unix(), Healthy: healthy}, nil
}
