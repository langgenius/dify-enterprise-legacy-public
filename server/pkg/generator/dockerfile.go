package generator

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	config "github.com/langgenius/dify-enterprise/pkg/apis/generator/v1"
	"gopkg.in/yaml.v3"
)

func NewGenerator(conf *config.Generator) *Generator {
	langF := func() map[string]*config.ImageAddr {
		res := map[string]*config.ImageAddr{}
		maps.Copy(res, conf.Python.Versions)
		return res
	}
	return &Generator{
		Config:    conf,
		languages: langF(),
		languageOption: &languageOption{
			pythonOption: &pythonOption{
				pipMirror:  conf.Python.PipMirror,
				minimalSDK: conf.Python.MinimalSDK,
				preCompile: func() string {
					if conf.Python.PreCompile {
						return "true"
					}
					return ""
				}(),
			},
		},
		globalOption: globalOption{
			repo: RepoType(conf.GetRepo()),
		},
	}
}

func UnzipDifyPkg(filename, dest string) error {
	r, err := zip.OpenReader(filename)
	if err != nil {
		return err
	}
	defer r.Close()
	os.MkdirAll(dest, 0755)

	extractAndWrite := func(f *zip.File) error {
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		path := filepath.Join(dest, f.Name)

		if !strings.HasPrefix(path, filepath.Clean(dest)+string(os.PathSeparator)) {
			return fmt.Errorf("illegal file path: %s", path)
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(path, 0755)
		} else {
			os.MkdirAll(filepath.Dir(path), 0755)
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0644)
			if errors.Is(err, os.ErrPermission) {
				return nil
			}
			if err != nil {
				return err
			}
			defer f.Close()

			_, err = io.Copy(f, rc)
			if err != nil {
				return err
			}
		}
		return nil
	}

	for _, f := range r.File {
		err := extractAndWrite(f)
		if err != nil {
			return err
		}
	}
	return nil
}

func (g *Generator) Languages() []string {
	res := []string{}
	for k := range g.languages {
		res = append(res, k)
	}
	return res
}

func (g *Generator) Support(l string) bool {
	return slices.Contains(g.Languages(), l)
}

// Run generates a build context. When compress is true, the caller owns the
// returned archive and must remove it after use.
func (g *Generator) Run(pluginPath string, dst string, compress bool) (string, string, error) {
	if err := os.MkdirAll(dst, 0755); err != nil {
		return "", "", err
	}
	tempPath, err := os.MkdirTemp(dst, "build-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(tempPath)
	err = UnzipDifyPkg(pluginPath, tempPath)
	if err != nil {
		return "", "", err
	}

	manifest := path.Join(tempPath, "manifest.yaml")

	m, err := g.ParseManifest(manifest)
	if err != nil {
		return "", "", err
	}
	output, err := g.GenerateDockerfile(m.Language(), tempPath)
	if err != nil {
		return "", "", err
	}
	archiveName := ""
	if compress {
		archiveName, err = Compression(tempPath, dst, m.Identity())
		if err != nil {
			return "", "", err
		}
	}
	return string(output), archiveName, nil
}

func (g *Generator) ParseManifest(filename string) (*DifyPkg, error) {
	f, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var manifest DifyPkg
	err = yaml.Unmarshal(f, &manifest)
	if err != nil {
		return nil, err
	}
	return &manifest, nil
}

//go:embed entrypoint.sh
var entrypoint string

//go:embed comparepip.sh
var comparePip string

func (g *Generator) GenerateDockerfile(lang, dst string) ([]byte, error) {
	if !g.Support(lang) {
		return nil, errors.ErrUnsupported
	}

	entrypointPath := filepath.Join(dst, "entrypoint.sh")
	err := os.WriteFile(entrypointPath, []byte(entrypoint), 0644)
	if err != nil {
		return nil, err
	}

	comparePipPath := filepath.Join(dst, "comparepip.sh")
	err = os.WriteFile(comparePipPath, []byte(comparePip), 0644)
	if err != nil {
		return nil, err
	}

	dockerfilePath := filepath.Join(dst, "Dockerfile")

	dockerfile, err := g.gen(lang, dst)
	if err != nil {
		return nil, err
	}

	err = os.WriteFile(dockerfilePath, dockerfile, 0644)
	if err != nil {
		return nil, err
	}
	return dockerfile, nil
}

func getCategory(lang string) Lang {
	if strings.HasPrefix(lang, "python") {
		return LangPython
	}
	return LangUnknow
}

func (g *Generator) gen(lang, dst string) ([]byte, error) {
	imageAddr := g.languages[lang]
	baseAddr := ""
	switch g.globalOption.repo {
	case RepoLambda:
		baseAddr = imageAddr.Lambda
	case RepoDockerHub:
		baseAddr = imageAddr.Dockerhub
	case RepoCustom:
		baseAddr = imageAddr.Custom
	case RepoLanggenius:
		baseAddr = imageAddr.Langgenius
	}

	switch getCategory(lang) {
	case LangPython:
		useUv := ""
		if _, err := os.Stat(filepath.Join(dst, "pyproject.toml")); err == nil {
			useUv = "true"
		}
		return genPython(string(g.globalOption.repo), baseAddr, *g.languageOption.pythonOption, useUv)
	}
	return nil, nil
}

//go:embed python.tmpl
var pythonTmpl string

func genPython(repo, baseAddr string, option pythonOption, useUv string) ([]byte, error) {
	buf := new(bytes.Buffer)
	tmpl, err := template.New("python").Parse(pythonTmpl)
	if err != nil {
		return nil, err
	}
	pipUrl, err := url.Parse(option.pipMirror)
	if err != nil {
		return nil, err
	}
	tmpl.Execute(buf, map[string]string{
		"Addr":       baseAddr,
		"Repo":       repo,
		"PipMirror":  option.pipMirror,
		"PipHost":    pipUrl.Host,
		"PreCompile": option.preCompile,
		"UseUv":      useUv,
	})
	return buf.Bytes(), nil
}

// Compression writes a uniquely named archive in dst. The caller must remove
// the returned file after use; failed archives are removed here.
func Compression(src string, dst string, name string) (archiveName string, err error) {
	f, err := os.CreateTemp(dst, strings.TrimSuffix(name, ".tar")+"-*.tar")
	if err != nil {
		return "", err
	}
	archiveName = f.Name()

	gz := gzip.NewWriter(f)
	w := tar.NewWriter(gz)
	defer func() {
		// Flush in order and report trailer/write failures before publishing the path.
		err = errors.Join(err, w.Close(), gz.Close(), f.Close())
		if err != nil {
			err = errors.Join(err, os.Remove(f.Name()))
			archiveName = ""
		}
	}()

	err = filepath.Walk(src, func(file string, fi os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if file == archiveName {
			return nil
		}
		header, err := tar.FileInfoHeader(fi, file)
		if err != nil {
			return err
		}
		relPath, err := filepath.Rel(src, file)
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relPath)
		if err := w.WriteHeader(header); err != nil {
			return err
		}

		if !fi.IsDir() {
			data, err := os.Open(file)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(w, data)
			return errors.Join(copyErr, data.Close())
		}
		return nil
	})
	return archiveName, err
}
