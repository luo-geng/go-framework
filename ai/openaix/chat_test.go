package openaix

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// chatStub 记录请求并按给定响应体应答的 OpenAI 兼容桩服务。
type chatStub struct {
	path   string
	auth   string
	body   []byte
	status int
	resp   string
}

func newChatServer(t *testing.T, stub *chatStub) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stub.path = r.URL.Path
		stub.auth = r.Header.Get("Authorization")
		stub.body, _ = io.ReadAll(r.Body)
		status := stub.status
		if status == 0 {
			status = http.StatusOK
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(stub.resp))
	}))
	t.Cleanup(srv.Close)
	return srv
}

const chatOK = `{"id":"resp-1","object":"response","created_at":1,"model":"m","status":"completed",
"output":[{"type":"message","id":"msg-1","status":"completed","role":"assistant",
"content":[{"type":"output_text","text":"你好","annotations":[],"logprobs":[]}]}]}`

// TestChat_Complete_基本请求与响应：路径、鉴权、instructions/input 结构与返回文本。
func TestChat_Complete_基本请求与响应(t *testing.T) {
	stub := &chatStub{resp: chatOK}
	srv := newChatServer(t, stub)

	c := &Chat{BaseURL: srv.URL + "/v1", APIKey: "test-key", Model: "qwen-test"}
	text, err := c.Complete(context.Background(), "你是助手", "你好")
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if text != "你好" {
		t.Errorf("返回文本 = %q", text)
	}
	if stub.path != "/v1/responses" {
		t.Errorf("请求路径 = %q", stub.path)
	}
	if stub.auth != "Bearer test-key" {
		t.Errorf("Authorization = %q", stub.auth)
	}
	var req map[string]any
	if err := json.Unmarshal(stub.body, &req); err != nil {
		t.Fatalf("请求体非 JSON: %v", err)
	}
	if req["model"] != "qwen-test" || req["instructions"] != "你是助手" || req["input"] != "你好" {
		t.Errorf("请求体字段不符: %v", req)
	}
}

// TestChat_Complete_空system省略instructions：无系统提示时不发送该字段。
func TestChat_Complete_空system省略instructions(t *testing.T) {
	stub := &chatStub{resp: chatOK}
	srv := newChatServer(t, stub)

	c := &Chat{BaseURL: srv.URL + "/v1", Model: "m"}
	if _, err := c.Complete(context.Background(), "", "你好"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if strings.Contains(string(stub.body), `"instructions"`) {
		t.Errorf("空 system 不应发送 instructions: %s", stub.body)
	}
}

// TestChat_Complete_Params并入并忽略保留键：附加参数原样进请求体，
// model/input/instructions 键被忽略，同名字段覆盖且不产生重复键。
func TestChat_Complete_Params并入并忽略保留键(t *testing.T) {
	stub := &chatStub{resp: chatOK}
	srv := newChatServer(t, stub)

	c := &Chat{
		BaseURL: srv.URL + "/v1", Model: "real-model",
		Params: map[string]any{
			"temperature":  0.3,
			"top_p":        0.9,
			"model":        "evil-model",
			"input":        "evil-input",
			"instructions": "evil-instructions",
		},
	}
	if _, err := c.Complete(context.Background(), "s", "u"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	var req map[string]any
	if err := json.Unmarshal(stub.body, &req); err != nil {
		t.Fatalf("请求体非 JSON: %v", err)
	}
	if req["temperature"] != 0.3 || req["top_p"] != 0.9 {
		t.Errorf("附加参数未并入: %v", req)
	}
	if req["model"] != "real-model" || req["input"] != "u" || req["instructions"] != "s" {
		t.Errorf("保留键被 Params 覆盖: %v", req)
	}
	// 同键覆盖语义：请求体中 model 只出现一次
	if n := strings.Count(string(stub.body), `"model"`); n != 1 {
		t.Errorf(`请求体 "model" 出现 %d 次: %s`, n, stub.body)
	}
	// Params 不应被实现侧篡改（调用方复用）
	if c.Params["model"] != "evil-model" || len(c.Params) != 5 {
		t.Errorf("Params 被修改: %v", c.Params)
	}
}

// TestChat_Complete_空APIKey不携带Authorization：内网免鉴权服务场景。
func TestChat_Complete_空APIKey不携带Authorization(t *testing.T) {
	stub := &chatStub{resp: chatOK}
	srv := newChatServer(t, stub)

	c := &Chat{BaseURL: srv.URL + "/v1", Model: "m"}
	if _, err := c.Complete(context.Background(), "s", "u"); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if stub.auth != "" {
		t.Errorf("空 APIKey 不应携带 Authorization，实际 %q", stub.auth)
	}
}

// TestChat_Complete_空输出报错：无文本输出属异常响应，错误含状态。
func TestChat_Complete_空输出报错(t *testing.T) {
	stub := &chatStub{resp: `{"id":"x","object":"response","created_at":1,"model":"m","status":"failed","output":[]}`}
	srv := newChatServer(t, stub)

	c := &Chat{BaseURL: srv.URL + "/v1", Model: "m"}
	_, err := c.Complete(context.Background(), "s", "u")
	if err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("期望含状态的报错，得到: %v", err)
	}
}

// TestChat_Complete_非2xx报错：错误信息含状态码。
func TestChat_Complete_非2xx报错(t *testing.T) {
	stub := &chatStub{status: http.StatusBadRequest, resp: `{"error":{"message":"bad request"}}`}
	srv := newChatServer(t, stub)

	c := &Chat{BaseURL: srv.URL + "/v1", Model: "m"}
	_, err := c.Complete(context.Background(), "s", "u")
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("期望含状态码的错误，得到: %v", err)
	}
}

// TestChat_CompleteStream_增量文本拼接：两个 output_text.delta 事件 + completed，非文本事件跳过。
func TestChat_CompleteStream_增量文本拼接(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fl := w.(http.Flusher)
		write := func(ev string) {
			fmt.Fprintf(w, "data: %s\n\n", ev)
			fl.Flush()
		}
		write(`{"type":"response.created","sequence_number":0,"response":{"id":"r1","object":"response","created_at":1,"model":"m","status":"in_progress","output":[]}}`)
		for i, piece := range []string{"你", "好"} {
			write(fmt.Sprintf(`{"type":"response.output_text.delta","content_index":0,"item_id":"msg-1","output_index":0,"sequence_number":%d,"delta":%q,"logprobs":[]}`, i+1, piece))
		}
		write(`{"type":"response.completed","sequence_number":3,"response":{"id":"r1","object":"response","created_at":1,"model":"m","status":"completed","output":[]}}`)
	}))
	t.Cleanup(srv.Close)

	c := &Chat{BaseURL: srv.URL + "/v1", Model: "m"}
	s := c.CompleteStream(context.Background(), "s", "u")
	defer s.Close()
	var sb strings.Builder
	for s.Next() {
		sb.WriteString(s.Text())
	}
	if err := s.Err(); err != nil {
		t.Fatalf("流式读取: %v", err)
	}
	if sb.String() != "你好" {
		t.Errorf("拼接结果 = %q", sb.String())
	}
}
