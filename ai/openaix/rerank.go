package openaix

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Reranker 重排序客户端（bge-reranker-v2-m3 等）。非 OpenAI 标准接口，采用
// Jina / Xinference 风格的 POST {BaseURL}/rerank 协议（BaseURL 约定含 /v1，
// 与模型配置页存储格式一致）；同时兼容 TEI 的裸数组响应。
type Reranker struct {
	BaseURL string
	APIKey  string // 为空则不发送 Authorization（内网免鉴权服务）
	Model   string
	HC      *http.Client
}

// rerankResponse 兼容两种响应形态：
//   - Jina/Xinference：{"results":[{"index":0,"relevance_score":0.9}]}
//   - TEI：裸数组 [{"index":0,"score":0.9}]
type rerankResult struct {
	Index          int      `json:"index"`
	RelevanceScore *float64 `json:"relevance_score"`
	Score          *float64 `json:"score"`
}

func (r *rerankResult) score() float64 {
	if r.RelevanceScore != nil {
		return *r.RelevanceScore
	}
	if r.Score != nil {
		return *r.Score
	}
	return 0
}

// Rerank 对 docs 按与 query 的相关性打分；返回与 docs 等长、按输入顺序对齐的得分。
// 服务端返回条数与输入不符或 index 越界视为协议错误（不静默补零，避免错误阈值截断）。
func (r *Reranker) Rerank(ctx context.Context, query string, docs []string) ([]float64, error) {
	if len(docs) == 0 {
		return nil, nil
	}
	body, err := json.Marshal(map[string]any{
		"model":     r.Model,
		"query":     query,
		"documents": docs,
	})
	if err != nil {
		return nil, err
	}
	// 规范化 BaseURL（去尾斜杠及误填的 /rerank、/models 后缀），避免拼出 //rerank 或 /v1/models/rerank
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, NormalizeRerankURL(r.BaseURL)+"/rerank", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if r.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+r.APIKey)
	}
	hc := r.HC
	if hc == nil {
		hc = defaultHTTPClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("rerank 请求失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rerank 返回 HTTP %d: %s", resp.StatusCode, truncate(string(raw), 200))
	}

	var results []rerankResult
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		// TEI 裸数组形态
		if err := json.Unmarshal(trimmed, &results); err != nil {
			return nil, fmt.Errorf("rerank 响应解析失败: %w", err)
		}
	} else {
		var obj struct {
			Results []rerankResult `json:"results"`
		}
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil, fmt.Errorf("rerank 响应解析失败: %w", err)
		}
		results = obj.Results
	}
	if len(results) != len(docs) {
		return nil, fmt.Errorf("rerank 返回 %d 条，与输入 %d 条不符", len(results), len(docs))
	}
	scores := make([]float64, len(docs))
	seen := make([]bool, len(docs))
	for _, it := range results {
		if it.Index < 0 || it.Index >= len(docs) || seen[it.Index] {
			return nil, fmt.Errorf("rerank 返回非法 index %d", it.Index)
		}
		seen[it.Index] = true
		scores[it.Index] = it.score()
	}
	return scores, nil
}

// NormalizeRerankURL 规范化 Rerank 服务基地址：剥离尾斜杠及误填的 /rerank、/models 后缀，
// 供 Rerank 请求与连通性诊断共用，保证请求地址恒为 {base}/rerank。
func NormalizeRerankURL(base string) string {
	b := strings.TrimRight(base, "/")
	for {
		prev := b
		for _, suffix := range []string{"/rerank", "/models"} {
			if strings.HasSuffix(b, suffix) {
				b = strings.TrimRight(strings.TrimSuffix(b, suffix), "/")
			}
		}
		if b == prev {
			return b
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
