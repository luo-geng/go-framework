package openaix

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestEmbedder_Embed_按index乱序对齐：返回 data 乱序时按 index 落位，float64 转 float32。
func TestEmbedder_Embed_按index乱序对齐(t *testing.T) {
	var gotPath string
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		// 故意乱序返回
		_, _ = w.Write([]byte(`{"object":"list","model":"bge-m3","data":[
			{"object":"embedding","index":1,"embedding":[0.5,0.6]},
			{"object":"embedding","index":0,"embedding":[0.1,0.2]}
		],"usage":{"prompt_tokens":2,"total_tokens":2}}`))
	}))
	t.Cleanup(srv.Close)

	e := &Embedder{BaseURL: srv.URL + "/v1", APIKey: "k", Model: "bge-m3"}
	vecs, err := e.Embed(context.Background(), []string{"甲", "乙"})
	if err != nil {
		t.Fatalf("Embed: %v", err)
	}
	if gotPath != "/v1/embeddings" {
		t.Errorf("请求路径 = %q", gotPath)
	}
	var req map[string]any
	if err := json.Unmarshal(gotBody, &req); err != nil {
		t.Fatalf("请求体非 JSON: %v", err)
	}
	if req["model"] != "bge-m3" {
		t.Errorf("model = %v", req["model"])
	}
	if len(vecs) != 2 || vecs[0][0] != 0.1 || vecs[1][0] != 0.5 {
		t.Errorf("乱序对齐失败: %v", vecs)
	}
}

// TestEmbedder_Embed_数量不符报错：返回条数与输入不一致属异常。
func TestEmbedder_Embed_数量不符报错(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"object":"list","model":"m","data":[{"object":"embedding","index":0,"embedding":[0.1]}]}`))
	}))
	t.Cleanup(srv.Close)

	e := &Embedder{BaseURL: srv.URL + "/v1", Model: "m"}
	if _, err := e.Embed(context.Background(), []string{"甲", "乙"}); err == nil {
		t.Fatal("数量不符应报错")
	}
}

// TestEmbedder_Embed_空输入不发请求：空切片直接返回 nil。
func TestEmbedder_Embed_空输入不发请求(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	t.Cleanup(srv.Close)

	e := &Embedder{BaseURL: srv.URL + "/v1", Model: "m"}
	vecs, err := e.Embed(context.Background(), nil)
	if err != nil || vecs != nil {
		t.Fatalf("空输入应返回 nil,nil，得到 %v,%v", vecs, err)
	}
	if called {
		t.Error("空输入不应发起请求")
	}
}
