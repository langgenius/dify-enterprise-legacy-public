package generator

import (
	"fmt"

	config "github.com/langgenius/dify-enterprise/pkg/apis/generator/v1"
)

type Generator struct {
	Config         *config.Generator
	languages      map[string]*config.ImageAddr
	languageOption *languageOption
	globalOption   globalOption
}

type languageOption struct {
	pythonOption *pythonOption
}

type pythonOption struct {
	pipMirror  string
	minimalSDK string
	preCompile string
}

type globalOption struct {
	repo RepoType
}

type DifyPkg struct {
	Meta    DifyPkgMeta `yaml:"meta"`
	Name    string      `yaml:"name"`
	Version string      `yaml:"version"`
}

type DifyPkgMeta struct {
	Version string        `yaml:"version"`
	Arch    []string      `yaml:"arch"`
	Runner  DifyPkgRunner `yaml:"runner"`
}

type DifyPkgRunner struct {
	Language   string `yaml:"language"`
	Version    string `yaml:"version"`
	Entrypoint string `yaml:"entrypoint"`
}

func (d *DifyPkg) Language() string {
	return fmt.Sprintf("%s%s", d.Meta.Runner.Language, d.Meta.Runner.Version)
}

func (d *DifyPkg) Identity() string {
	return fmt.Sprintf("%s-%s.tar", d.Name, d.Version)
}

type RepoType string

const (
	RepoLambda     RepoType = "lambda"
	RepoDockerHub  RepoType = "dockerhub"
	RepoCustom     RepoType = "custom"
	RepoLanggenius RepoType = "langgenius"
)

type Lang string

const (
	LangUnknow Lang = "Unknow"
	LangPython Lang = "python"
)
