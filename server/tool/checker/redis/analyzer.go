package redis

import (
	"fmt"
	"go/ast"
	"log"
	"os"
	"sync"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/passes/inspect"
	"golang.org/x/tools/go/ast/inspector"
	"gopkg.in/yaml.v3"
)

const (
	redisClientTypeV8 = "*github.com/go-redis/redis/v8.Client"
	redisClientTypeV9 = "*github.com/redis/go-redis/v9.Client"
)

var (
	configFile        string
	loadConfigOnce    sync.Once
	allowedMethodsSet map[string]bool
)

type config struct {
	AllowedMethods []string `yaml:"allowedMethods"`
}

func NewAnalyzer() *analysis.Analyzer {
	analyzer := &analysis.Analyzer{
		Name:     "redis",
		Doc:      "checks for calls to unapproved Redis methods",
		Run:      run,
		Requires: []*analysis.Analyzer{inspect.Analyzer},
	}

	analyzer.Flags.StringVar(&configFile, "config", "config.yaml", "path to the redis allowed methods config file")
	return analyzer
}

func run(pass *analysis.Pass) (any, error) {
	var configErr error
	loadConfigOnce.Do(func() {
		if configFile == "" {
			configErr = fmt.Errorf("error: -config flag must be provided")
			return
		}
		yamlFile, err := os.ReadFile(configFile)
		if err != nil {
			configErr = fmt.Errorf("error reading config file %s: %w", configFile, err)
			return
		}

		var cfg config
		err = yaml.Unmarshal(yamlFile, &cfg)
		if err != nil {
			configErr = fmt.Errorf("error unmarshalling YAML from %s: %w", configFile, err)
			return
		}

		allowedMethodsSet = make(map[string]bool, len(cfg.AllowedMethods))
		for _, method := range cfg.AllowedMethods {
			allowedMethodsSet[method] = true
		}
		log.Printf("Successfully loaded %d allowed Redis methods from %s", len(allowedMethodsSet), configFile)
	})

	if configErr != nil {
		pass.Reportf(0, "Redis linter config error: %v", configErr)
		return nil, configErr
	}

	// Use the inspector to traverse the AST.
	insp := pass.ResultOf[inspect.Analyzer].(*inspector.Inspector)
	nodeFilter := []ast.Node{
		(*ast.CallExpr)(nil),
	}

	insp.Preorder(nodeFilter, func(n ast.Node) {
		callExpr := n.(*ast.CallExpr)

		selectorExpr, ok := callExpr.Fun.(*ast.SelectorExpr)
		if !ok {
			return
		}

		typ := pass.TypesInfo.TypeOf(selectorExpr.X)
		if typ == nil {
			return
		}

		// Check if the receiver's type is the Redis client we are targeting.
		typString := typ.String()
		if typString == redisClientTypeV8 || typString == redisClientTypeV9 {
			methodName := selectorExpr.Sel.Name
			if !allowedMethodsSet[methodName] {
				pass.Reportf(n.Pos(), "call to forbidden redis method '%s'. This method is not in the allowlist.", methodName)
			}
		}
	})

	return nil, nil
}
