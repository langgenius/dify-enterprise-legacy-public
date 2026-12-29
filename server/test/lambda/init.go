package lambda

// import (
// 	"log"

// 	"github.com/joho/godotenv"
// 	"github.com/kelseyhightower/envconfig"
// 	"github.com/langgenius/dify-plugin-serverless-connector/internal/aws"
// 	"github.com/langgenius/dify-enterprise/pkg/connector/types/app"
// )

// func init() {
// 	var config app.Config

// 	err := godotenv.Load()
// 	if err != nil {
// 		log.Panic("Error loading .env file")
// 	}

// 	err = envconfig.Process("", &config)
// 	if err != nil {
// 		log.Panic("Error processing environment variables")
// 	}

// 	aws.InitLambda(&config)
// }
