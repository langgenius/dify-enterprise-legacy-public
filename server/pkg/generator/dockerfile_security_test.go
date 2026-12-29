package generator

import (
	"strings"
	"testing"
)

func TestPythonDockerfileDoesNotCreateRuntimeUser(t *testing.T) {
	dockerfile, err := genPython(
		string(RepoLambda),
		"public.ecr.aws/docker/library/python:3.12-slim-bookworm",
		pythonOption{},
		"",
	)
	if err != nil {
		t.Fatalf("genPython: %v", err)
	}
	content := string(dockerfile)

	assertBefore(t, content, "/app/.venv/bin/pip install", "RUN chmod -R 755 /app/*.sh")

	for _, forbidden := range []string{"groupadd", "useradd", "chown -R", "USER 10001:10001", "USER dify"} {
		if strings.Contains(content, forbidden) {
			t.Fatalf("Dockerfile creates or switches runtime user with %q:\n%s", forbidden, content)
		}
	}
}

func TestPythonLambdaDockerfileUsesMultiStageBuild(t *testing.T) {
	baseImage := "public.ecr.aws/docker/library/python:3.12-slim-bookworm"
	dockerfile, err := genPython(
		string(RepoLambda),
		baseImage,
		pythonOption{},
		"true",
	)
	if err != nil {
		t.Fatalf("genPython: %v", err)
	}
	content := string(dockerfile)

	builder := "FROM " + baseImage + " AS builder"
	runtime := "FROM " + baseImage + " AS runtime"
	assertBefore(t, content, "RUN python -m pip install --no-cache-dir uv", "RUN uv sync --no-dev --no-cache")
	assertBefore(t, content, builder, "RUN uv sync --no-dev --no-cache")
	assertBefore(t, content, "RUN uv sync --no-dev --no-cache", runtime)
	assertBefore(t, content, runtime, "COPY --from=builder /app /app")
	assertBefore(t, content, runtime, "COPY --from=public.ecr.aws/awsguru/aws-lambda-adapter:0.8.4")
	assertBefore(t, content, "COPY --from=builder /app /app", `ENTRYPOINT ["/app/entrypoint.sh"]`)

	runtimeContent := content[strings.Index(content, runtime):]
	if strings.Contains(runtimeContent, "build-essential") {
		t.Fatalf("Lambda runtime stage contains build-essential:\n%s", content)
	}
	if !strings.Contains(runtimeContent, "ffmpeg") {
		t.Fatalf("Lambda runtime stage must retain ffmpeg compatibility:\n%s", content)
	}
}

func TestPythonNonLambdaDockerfileRemainsSingleStage(t *testing.T) {
	dockerfile, err := genPython(
		string(RepoDockerHub),
		"docker.io/library/python:3.12",
		pythonOption{},
		"",
	)
	if err != nil {
		t.Fatalf("genPython: %v", err)
	}
	content := string(dockerfile)

	if strings.Contains(content, " AS builder") || strings.Contains(content, " AS runtime") {
		t.Fatalf("non-Lambda Dockerfile unexpectedly uses Lambda stages:\n%s", content)
	}
	if !strings.Contains(content, "ffmpeg") || !strings.Contains(content, "build-essential") {
		t.Fatalf("non-Lambda Dockerfile lost existing system dependencies:\n%s", content)
	}
}

func assertBefore(t *testing.T, content, first, second string) {
	t.Helper()
	firstIndex := strings.Index(content, first)
	if firstIndex < 0 {
		t.Fatalf("%q not found in Dockerfile:\n%s", first, content)
	}
	secondIndex := strings.Index(content, second)
	if secondIndex < 0 {
		t.Fatalf("%q not found in Dockerfile:\n%s", second, content)
	}
	if firstIndex >= secondIndex {
		t.Fatalf("%q must appear before %q in Dockerfile:\n%s", first, second, content)
	}
}
