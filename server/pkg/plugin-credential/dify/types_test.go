package dify_test

import (
    "testing"

    "github.com/langgenius/dify-enterprise/pkg/plugin-credential/dify"
)

func TestNormalizeModelType(t *testing.T) {
    cases := []struct {
        input string
        want  string
    }{
        {"text-generation", "llm"},
        {"embeddings", "text-embedding"},
        {"reranking", "rerank"},
        {"llm", "llm"},
        {"text-embedding", "text-embedding"},
        {"rerank", "rerank"},
        {"speech2text", "speech2text"},
        {"tts", "tts"},
        {"moderation", "moderation"},
        {"unknown", "unknown"},
    }
    for _, c := range cases {
        got := string(dify.NormalizeModelType(dify.ModelType(c.input)))
        if got != c.want {
            t.Errorf("NormalizeModelType(%q) = %q, want %q", c.input, got, c.want)
        }
    }
}
