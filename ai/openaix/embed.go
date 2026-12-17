package openaix

import (
	"context"
	"fmt"
	"net/http"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

// Embedder OpenAI 兼容向量化客户端（bge-m3 等 dense 模型）。
type Embedder struct {
	BaseURL string
	APIKey  string
	Model   string
	HC      *http.Client
}

// Embed 批量向量化；返回与输入等长、按 index 对齐的 [][]float32；空输入返回 nil, nil。
func (e *Embedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	hc := e.HC
	if hc == nil {
		hc = defaultHTTPClient
	}
	cli := openai.NewClient(
		option.WithBaseURL(e.BaseURL),
		option.WithAPIKey(e.APIKey),
		option.WithHTTPClient(hc),
	)
	resp, err := cli.Embeddings.New(ctx, openai.EmbeddingNewParams{
		Model: e.Model,
		Input: openai.EmbeddingNewParamsInputUnion{OfArrayOfStrings: texts},
	})
	if err != nil {
		return nil, err
	}
	if len(resp.Data) != len(texts) {
		return nil, fmt.Errorf("embedding 返回 %d 条，与输入 %d 条不符", len(resp.Data), len(texts))
	}
	out := make([][]float32, len(texts))
	for _, d := range resp.Data {
		if d.Index < 0 || int(d.Index) >= len(texts) {
			return nil, fmt.Errorf("embedding 返回非法 index %d", d.Index)
		}
		if len(d.Embedding) == 0 {
			return nil, fmt.Errorf("embedding index %d 向量为空", d.Index)
		}
		vec := make([]float32, len(d.Embedding))
		for i, f := range d.Embedding {
			vec[i] = float32(f)
		}
		out[d.Index] = vec
	}
	return out, nil
}
