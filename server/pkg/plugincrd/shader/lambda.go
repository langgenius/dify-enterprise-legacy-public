package shader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/iam"
	"github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

const (
	DIFY_PLUGIN_LAMBDA_EXECUTION_ROLE = "dify-plugin-lambda-execution-role"
)

var (
	lambdaClient *lambda.Client
	accountID    string
	iamClient    *iam.Client
)

type LambdaConfig struct {
	Region                string               `json:"region"`
	AccessKey             string               `json:"accessKey"`
	SecretKey             string               `json:"secretKey"`
	PluginDaemonPublicURL string               `json:"pluginDaemonPublicURL"`
	FunctionMemorySize    int32                `json:"functionMemorySize"`
	Registry              plugincrdv1.Registry `json:"registry"`
	FunctionName          string               `json:"functionName"`
	FunctionTimeout       int32                `json:"functionTimeout"`
	KeepAliveDuration     int64                `json:"keepAliveDuration"`
}

type LambdaResp struct {
	URL string `json:"url"`
}

func runLambda(conf LambdaConfig) error {
	var err error
	ctx := context.Background()
	c, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(conf.Region), awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(conf.AccessKey, conf.SecretKey, "")))
	if err != nil {
		return err
	}

	if lambdaClient == nil {
		stsClient := sts.NewFromConfig(c)
		identity, err := stsClient.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
		if err != nil {
			return err
		}
		accountID = *identity.Account

		lambdaClient = lambda.NewFromConfig(c)
	}

	if iamClient == nil {
		iamClient = iam.NewFromConfig(c)
	}

	functionName := aws.String(conf.FunctionName)
	_, err = lambdaClient.GetFunction(ctx, &lambda.GetFunctionInput{
		FunctionName: functionName,
	})

	if err != nil {
		if !isNotfoundException(err) {
			return err
		}
	} else {
		_, err = lambdaClient.DeleteFunction(ctx, &lambda.DeleteFunctionInput{
			FunctionName: functionName,
		})
		if err != nil {
			return err
		}
	}

	roleArn, err := getOrCreateLambdaExecutionRole(ctx)
	if err != nil {
		return err
	}
	success := false
	createOutput, err := lambdaClient.CreateFunction(ctx, &lambda.CreateFunctionInput{
		FunctionName: functionName,
		Role:         aws.String(roleArn),
		PackageType:  lambdatypes.PackageTypeImage,
		Code: &lambdatypes.FunctionCode{
			ImageUri: imageFullAddress(conf.Registry),
		},
		Timeout: aws.Int32(conf.FunctionTimeout),
		Environment: &lambdatypes.Environment{
			Variables: map[string]string{
				"AWS_LWA_INVOKE_MODE":    "response_stream",
				"DIFY_PLUGIN_DAEMON_URL": conf.PluginDaemonPublicURL,
			},
		},
		MemorySize: aws.Int32(conf.FunctionMemorySize),
	})
	if err != nil {
		return err
	}

	defer func() {
		if !success {
			if _, err := lambdaClient.DeleteFunction(ctx, &lambda.DeleteFunctionInput{
				FunctionName: functionName,
			}); err != nil {
				logger.Error("failed to delete Lambda function", "error", err)
			}
		}
	}()

	if createOutput.FunctionArn == nil {
		return err
	}

	urlOutput, err := lambdaClient.CreateFunctionUrlConfig(ctx, &lambda.CreateFunctionUrlConfigInput{
		FunctionName: functionName,
		AuthType:     lambdatypes.FunctionUrlAuthTypeNone,
		InvokeMode:   lambdatypes.InvokeModeResponseStream,
	})

	url := ""
	if err != nil {
		if !isConflictException(err) {
			return err
		}
		getUrlOutput, err := lambdaClient.GetFunctionUrlConfig(ctx, &lambda.GetFunctionUrlConfigInput{
			FunctionName: functionName,
		})

		if err != nil {
			return err
		}
		url = *getUrlOutput.FunctionUrl

	} else {
		url = *urlOutput.FunctionUrl
	}

	if url == "" {
		return errors.New("Lambda invalid output")
	}

	_, err = lambdaClient.AddPermission(ctx, &lambda.AddPermissionInput{
		FunctionName:        functionName,
		StatementId:         aws.String("FunctionURLAllowPublicAccess"),
		Principal:           aws.String("*"),
		Action:              aws.String("lambda:InvokeFunctionUrl"),
		FunctionUrlAuthType: lambdatypes.FunctionUrlAuthTypeNone,
	})

	if err != nil {
		if !isConflictException(err) {
			return err
		}
	}
	success = true
	logger.Info("created function", "name", *functionName, "url", url)
	resp := LambdaResp{
		URL: url,
	}
	err = writeToFile(respFile, resp)
	if err != nil {
		return err
	}

	ticker := time.NewTicker(time.Duration(conf.KeepAliveDuration) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case t := <-ticker.C:
			logger.Info("shader keep alive", "time", t)
			preheat(url)
		}
	}
}

func isNotfoundException(err error) bool {
	var errorType *lambdatypes.ResourceNotFoundException
	return errors.As(err, &errorType)
}

func isConflictException(err error) bool {
	var errorType *lambdatypes.ResourceConflictException
	return errors.As(err, &errorType)
}

func getOrCreateLambdaExecutionRole(ctx context.Context) (string, error) {
	_, err := iamClient.GetRole(ctx, &iam.GetRoleInput{
		RoleName: aws.String(DIFY_PLUGIN_LAMBDA_EXECUTION_ROLE),
	})

	if err == nil {
		return fmt.Sprintf("arn:aws:iam::%s:role/%s", accountID, DIFY_PLUGIN_LAMBDA_EXECUTION_ROLE), nil
	}

	assumeRolePolicyDocument := `{
		"Version": "2012-10-17",
		"Statement": [
			{
				"Effect": "Allow",
				"Principal": {
					"Service": "lambda.amazonaws.com"
				},
				"Action": "sts:AssumeRole"
			}
		]
	}`

	createRoleOutput, err := iamClient.CreateRole(ctx, &iam.CreateRoleInput{
		RoleName:                 aws.String(DIFY_PLUGIN_LAMBDA_EXECUTION_ROLE),
		AssumeRolePolicyDocument: aws.String(assumeRolePolicyDocument),
	})
	if err != nil {
		return "", err
	}

	_, err = iamClient.AttachRolePolicy(ctx, &iam.AttachRolePolicyInput{
		RoleName:  aws.String(DIFY_PLUGIN_LAMBDA_EXECUTION_ROLE),
		PolicyArn: aws.String("arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"),
	})

	if err != nil {
		_, newerr := iamClient.DeleteRole(ctx, &iam.DeleteRoleInput{
			RoleName: aws.String(DIFY_PLUGIN_LAMBDA_EXECUTION_ROLE),
		})
		if newerr != nil {
			return "", err
		}
		return "", err
	}
	return *createRoleOutput.Role.Arn, nil
}

func imageFullAddress(r plugincrdv1.Registry) *string {
	imageName := path.Join(r.ImagePrefix, r.ImageName)
	imageNameWithTag := fmt.Sprintf("%s:%s", imageName, r.ImageTag)
	return &imageNameWithTag
}

func writeToFile(p string, r LambdaResp) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0644)
}

func readFromFile(p string) (LambdaResp, error) {
	data, err := os.ReadFile(p)
	if err != nil {
		return LambdaResp{}, err
	}
	var l LambdaResp
	err = json.Unmarshal(data, &l)
	if err != nil {
		return LambdaResp{}, err
	}
	return l, nil
}

func preheat(url string) {
	_, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		logger.Error("preheat request failed", "error", err)
	}
}
