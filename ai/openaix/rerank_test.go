package openaix

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// rerankServer 构造记录请求体、返回固定响应的测试服务器。
func rerankServer(t *testing.T, status int, resp string, gotReq *map[string]any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/rerank" {
			t.Errorf("路径 = %s，期望 /v1/rerank", r.URL.Path)
		}
		if gotReq != nil {
			if err := json.NewDecoder(r.Body).Decode(gotReq); err != nil {
				t.Errorf("请求体解析失败: %v", err)
			}
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(resp))
	}))
}

func TestRerankJinaStyle(t *testing.T) {
	var req map[string]any
	srv := rerankServer(t, 200, `{"results":[{"index":1,"relevance_score":0.9},{"index":0,"relevance_score":0.1}]}`, &req)
	defer srv.Close()
	r := &Reranker{BaseURL: srv.URL + "/v1", APIKey: "k", Model: "bge-reranker-v2-m3"}
	scores, err := r.Rerank(context.Background(), "q", []string{"d0", "d1"})
	if err != nil {
		t.Fatal(err)
	}
	// 得分按输入 docs 顺序对齐，而非返回顺序
	if len(scores) != 2 || scores[0] != 0.1 || scores[1] != 0.9 {
		t.Fatalf("scores = %v", scores)
	}
	if req["model"] != "bge-reranker-v2-m3" || req["query"] != "q" {
		t.Fatalf("请求体 = %v", req)
	}
	docs := req["documents"].([]any)
	if len(docs) != 2 || docs[0] != "d0" {
		t.Fatalf("documents = %v", docs)
	}
}

func TestRerankTEIBareArray(t *testing.T) {
	srv := rerankServer(t, 200, `[{"index":0,"score":0.7},{"index":1,"score":0.2}]`, nil)
	defer srv.Close()
	r := &Reranker{BaseURL: srv.URL + "/v1", Model: "m"}
	scores, err := r.Rerank(context.Background(), "q", []string{"a", "b"})
	if err != nil {
		t.Fatal(err)
	}
	if scores[0] != 0.7 || scores[1] != 0.2 {
		t.Fatalf("scores = %v", scores)
	}
}

func TestRerankErrors(t *testing.T) {
	// HTTP 错误状态
	srv := rerankServer(t, 500, `boom`, nil)
	r := &Reranker{BaseURL: srv.URL + "/v1", Model: "m"}
	if _, err := r.Rerank(context.Background(), "q", []string{"a"}); err == nil {
		t.Fatal("HTTP 500 应报错")
	}
	srv.Close()

	// 条数不符
	srv = rerankServer(t, 200, `{"results":[{"index":0,"relevance_score":0.5}]}`, nil)
	defer srv.Close()
	r = &Reranker{BaseURL: srv.URL + "/v1", Model: "m"}
	if _, err := r.Rerank(context.Background(), "q", []string{"a", "b"}); err == nil {
		t.Fatal("条数不符应报错")
	}

	// index 越界
	srv2 := rerankServer(t, 200, `{"results":[{"index":5,"relevance_score":0.5}]}`, nil)
	defer srv2.Close()
	r2 := &Reranker{BaseURL: srv2.URL + "/v1", Model: "m"}
	if _, err := r2.Rerank(context.Background(), "q", []string{"a"}); err == nil {
		t.Fatal("index 越界应报错")
	}

	// 空输入不发请求
	if scores, err := r2.Rerank(context.Background(), "q", nil); err != nil || scores != nil {
		t.Fatalf("空输入应直接返回: %v %v", scores, err)
	}
}

func TestRerankBaseURLSuffixes(t *testing.T) {
	srv := rerankServer(t, 200, `{"results":[{"index":0,"relevance_score":0.8}]}`, nil)
	defer srv.Close()
	for _, base := range []string{
		srv.URL + "/v1/rerank",
		srv.URL + "/v1/rerank/",
		srv.URL + "/v1/models",
		srv.URL + "/v1/models/",
	} {
		r := &Reranker{BaseURL: base, Model: "qwen3-reranker"}
		scores, err := r.Rerank(context.Background(), "q", []string{"a"})
		if err != nil || len(scores) != 1 || scores[0] != 0.8 {
			t.Fatalf("BaseURL=%q: scores=%v err=%v", base, scores, err)
		}
	}
}

// BaseURL 带尾斜杠（如 http://host:8000/v1/）时不得拼出 //rerank 导致 404。
func TestRerankTrailingSlash(t *testing.T) {
	srv := rerankServer(t, 200, `{"results":[{"index":0,"relevance_score":0.8}]}`, nil)
	defer srv.Close()
	for _, base := range []string{srv.URL + "/v1/", srv.URL + "/v1///"} {
		r := &Reranker{BaseURL: base, Model: "bge-reranker-v2-m3"}
		scores, err := r.Rerank(context.Background(), "q", []string{"a"})
		if err != nil || len(scores) != 1 || scores[0] != 0.8 {
			t.Fatalf("BaseURL=%q: scores=%v err=%v", base, scores, err)
		}
	}
}
