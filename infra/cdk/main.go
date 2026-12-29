// Command cdk defines an optional, isolated registry and evidence store.
// No application runtime, network or database is provisioned by this stack.
package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsecr"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3"
	"github.com/aws/jsii-runtime-go"
)

func main() {
	defer jsii.Close()
	app := awscdk.NewApp(nil)
	define(app)
	app.Synth(nil)
}
func define(app awscdk.App) {
	stack := awscdk.NewStack(app, jsii.String("MinkaEvidence"), &awscdk.StackProps{TerminationProtection: jsii.Bool(true)})
	registry := awsecr.NewRepository(stack, jsii.String("ReleaseRegistry"), &awsecr.RepositoryProps{
		ImageTagMutability: awsecr.TagMutability_IMMUTABLE,
		ImageScanOnPush:    jsii.Bool(true),
		Encryption:         awsecr.RepositoryEncryption_AES_256(),
		RemovalPolicy:      awscdk.RemovalPolicy_RETAIN,
	})
	// CDK elides the service default. Make the reviewed template explicit.
	repo := registry.Node().DefaultChild().(awsecr.CfnRepository)
	repo.SetEncryptionConfiguration(&awsecr.CfnRepository_EncryptionConfigurationProperty{EncryptionType: jsii.String("AES256")})
	bucket := awss3.NewBucket(stack, jsii.String("Evidence"), &awss3.BucketProps{
		Encryption: awss3.BucketEncryption_S3_MANAGED, BlockPublicAccess: awss3.BlockPublicAccess_BLOCK_ALL(), EnforceSSL: jsii.Bool(true), Versioned: jsii.Bool(true),
		ObjectOwnership: awss3.ObjectOwnership_BUCKET_OWNER_ENFORCED, RemovalPolicy: awscdk.RemovalPolicy_RETAIN,
	})
	awscdk.NewCfnOutput(stack, jsii.String("RegistryURI"), &awscdk.CfnOutputProps{Value: registry.RepositoryUri()})
	awscdk.NewCfnOutput(stack, jsii.String("EvidenceBucket"), &awscdk.CfnOutputProps{Value: bucket.BucketName()})
}
