package llm

import (
	"context"
	"errors"
	"fmt"
	"time"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awscreds "github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/tmc/langchaingo/llms/bedrock"
)

// BedrockProviderConfig configures AWS Bedrock access. Unlike every other
// provider kind, credentials aren't a single bearer token: SigV4 needs an
// AWS access key + secret key (+ optional session token) and a region.
//
// Endpoint is deliberately unused here (kept only so callers built from
// resource.LLMProviderSpec don't need a special case): langchaingo's
// llms/bedrock client derives Bedrock's regional endpoint itself from
// Region via the AWS SDK, the same way the AWS CLI or any other AWS SDK
// caller does, rather than taking a raw invoke URL.
type BedrockProviderConfig struct {
	Name     string
	Endpoint string
	Region   string
	Model    string
	// AccessKeyID/SecretAccessKey/SessionToken come from the LLMProvider's
	// Secret when set explicitly; all empty means "use the ambient AWS
	// credential chain" (env vars, shared config, IAM role, etc.) via
	// aws-sdk-go-v2/config — the same resolution any AWS CLI/SDK caller gets.
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	Timeout         time.Duration
}

// NewBedrockProvider builds an LLMProvider backed by langchaingo's
// llms/bedrock client. It's also used by ProviderController's
// bedrockHealthCheck (internal/controllers/provider_controller.go) purely to
// validate that credentials resolve at all — building the AWS client here
// does not itself make a network call, the same property the previous
// hand-rolled SigV4 signer had.
func NewBedrockProvider(ctx context.Context, cfg BedrockProviderConfig) (LLMProvider, error) {
	if cfg.Region == "" {
		return nil, errors.New("bedrock provider requires a region")
	}
	awsCfgOpts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(cfg.Region)}
	if cfg.AccessKeyID != "" && cfg.SecretAccessKey != "" {
		awsCfgOpts = append(awsCfgOpts, awsconfig.WithCredentialsProvider(
			awscreds.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, cfg.SessionToken),
		))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, awsCfgOpts...)
	if err != nil {
		return nil, fmt.Errorf("resolve AWS credentials: %w", err)
	}

	opts := []bedrock.Option{bedrock.WithClient(bedrockruntime.NewFromConfig(awsCfg))}
	if cfg.Model != "" {
		opts = append(opts, bedrock.WithModel(cfg.Model))
	}
	model, err := bedrock.NewWithContext(ctx, opts...)
	if err != nil {
		return nil, err
	}
	return &langchainAdapter{name: cfg.Name, model: model, timeout: cfg.Timeout}, nil
}
