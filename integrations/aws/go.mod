module github.com/obahamondev/Minka/integrations/aws

go 1.26.0

require (
	github.com/aws/aws-sdk-go-v2 v1.51.3
	github.com/aws/aws-sdk-go-v2/credentials v1.22.4
	github.com/aws/aws-sdk-go-v2/service/cloudwatch v1.79.4
	github.com/aws/aws-sdk-go-v2/service/ecr v1.72.4
	github.com/aws/aws-sdk-go-v2/service/ecs v1.109.3
	github.com/aws/aws-sdk-go-v2/service/lambda v1.122.3
	github.com/aws/aws-sdk-go-v2/service/s3 v1.119.4
	github.com/aws/aws-sdk-go-v2/service/secretsmanager v1.53.4
	github.com/aws/aws-sdk-go-v2/service/sts v1.57.4
	github.com/go-jose/go-jose/v4 v4.1.8
	github.com/mattn/go-sqlite3 v1.14.55
	github.com/obahamondev/Minka v0.0.0
)

require (
	github.com/aws/aws-sdk-go-v2/aws/protocol/eventstream v1.8.3 // indirect
	github.com/aws/aws-sdk-go-v2/internal/configsources v1.5.21 // indirect
	github.com/aws/aws-sdk-go-v2/internal/endpoints/v2 v2.8.21 // indirect
	github.com/aws/aws-sdk-go-v2/internal/v4a v1.5.21 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/accept-encoding v1.13.33 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/checksum v1.11.22 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/presigned-url v1.14.21 // indirect
	github.com/aws/aws-sdk-go-v2/service/internal/s3shared v1.21.3 // indirect
	github.com/aws/smithy-go v1.33.0 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
)

replace github.com/obahamondev/Minka => ../..
