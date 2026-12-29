package shader

import (
	"encoding/json"
	"os"
)

func Run(mode string, config string) error {
	data, err := os.ReadFile(config)
	if err != nil {
		return err
	}
	switch mode {
	case "github":
		var githubConfig GithubConfig
		err = json.Unmarshal(data, &githubConfig)
		if err != nil {
			return err
		}
		err = runGithubAction(githubConfig)
		if err != nil {
			return err
		}
	case "lambda":
		var lambdaConfig LambdaConfig
		err = json.Unmarshal(data, &lambdaConfig)
		if err != nil {
			return err
		}
		go runHttpServer()
		err = runLambda(lambdaConfig)
		if err != nil {
			return err
		}
	}
	return nil
}
