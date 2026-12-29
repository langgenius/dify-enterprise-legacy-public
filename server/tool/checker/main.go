package main

import (
	"github.com/langgenius/dify-enterprise/tool/checker/redis"

	"golang.org/x/tools/go/analysis/multichecker"
)

func main() {
	multichecker.Main(
		redis.NewAnalyzer(),
	)
}
